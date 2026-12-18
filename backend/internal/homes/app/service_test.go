package app

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/olehmushka/dolen/backend/internal/homes/domain"
)

// fakeRepo is an in-memory Repository. parents maps a group to its parent
// ("" for a root group).
type fakeRepo struct {
	parents map[domain.GroupID]domain.GroupID
	homes   []domain.Home
	next    int
}

func newFakeRepo() *fakeRepo { return &fakeRepo{parents: map[domain.GroupID]domain.GroupID{}} }

func (r *fakeRepo) UpdateGroups(_ context.Context, fn func(GroupTree) error) error {
	// Write to a copy and keep it only on success, like a transaction.
	tx := &fakeTree{r: r, parents: map[domain.GroupID]domain.GroupID{}}
	for k, v := range r.parents {
		tx.parents[k] = v
	}
	if err := fn(tx); err != nil {
		return err
	}
	r.parents = tx.parents
	return nil
}

func (r *fakeRepo) CreateHome(_ context.Context, group domain.GroupID) (domain.HomeID, error) {
	if _, ok := r.parents[group]; group != "" && !ok {
		return "", domain.ErrGroupNotFound
	}
	r.next++
	id := domain.HomeID(fmt.Sprintf("home-%d", r.next))
	r.homes = append(r.homes, domain.Home{ID: id, Group: group})
	return id, nil
}

func (r *fakeRepo) ListHomes(context.Context) ([]domain.Home, error) { return r.homes, nil }

type fakeTree struct {
	r       *fakeRepo
	parents map[domain.GroupID]domain.GroupID
}

func (t *fakeTree) Chain(_ context.Context, id domain.GroupID) ([]domain.GroupID, error) {
	var chain []domain.GroupID
	for cur := id; cur != ""; cur = t.parents[cur] {
		if _, ok := t.parents[cur]; !ok {
			return nil, domain.ErrGroupNotFound
		}
		chain = append(chain, cur)
		if len(chain) > 64 {
			return nil, errors.New("fake: cycle in stored tree")
		}
	}
	return chain, nil
}

func (t *fakeTree) SubtreeHeight(_ context.Context, id domain.GroupID) (int, error) {
	if _, ok := t.parents[id]; !ok {
		return 0, domain.ErrGroupNotFound
	}
	h := 1
	for child, parent := range t.parents {
		if parent == id {
			ch, _ := t.SubtreeHeight(context.Background(), child)
			h = max(h, ch+1)
		}
	}
	return h, nil
}

func (t *fakeTree) Insert(_ context.Context, parent domain.GroupID) (domain.GroupID, error) {
	t.r.next++
	id := domain.GroupID(fmt.Sprintf("group-%d", t.r.next))
	t.parents[id] = parent
	return id, nil
}

func (t *fakeTree) SetParent(_ context.Context, id, parent domain.GroupID) error {
	t.parents[id] = parent
	return nil
}

// chain creates n nested groups and returns them, root first.
func chain(t *testing.T, s *Service, n int) []domain.GroupID {
	t.Helper()
	var ids []domain.GroupID
	var parent domain.GroupID
	for range n {
		id, err := s.CreateGroup(context.Background(), parent)
		if err != nil {
			t.Fatalf("create level %d: %v", len(ids)+1, err)
		}
		ids = append(ids, id)
		parent = id
	}
	return ids
}

func TestCreateGroupRefusesFifthLevel(t *testing.T) {
	s := NewService(newFakeRepo())
	levels := chain(t, s, domain.MaxDepth) // 4 levels pass
	if _, err := s.CreateGroup(context.Background(), levels[len(levels)-1]); !errors.Is(err, domain.ErrTooDeep) {
		t.Fatalf("fifth level: err = %v, want ErrTooDeep", err)
	}
}

func TestCreateGroupUnknownParent(t *testing.T) {
	s := NewService(newFakeRepo())
	if _, err := s.CreateGroup(context.Background(), "missing"); !errors.Is(err, domain.ErrGroupNotFound) {
		t.Fatalf("err = %v, want ErrGroupNotFound", err)
	}
}

func TestSetGroupParentRefusesCycle(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	s := NewService(repo)
	ids := chain(t, s, 3) // a -> b -> c
	a, b, c := ids[0], ids[1], ids[2]

	for _, tc := range []struct {
		name          string
		group, parent domain.GroupID
	}{
		{"self", a, a},
		{"child as parent", a, b},
		{"grandchild as parent", a, c},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := s.SetGroupParent(ctx, tc.group, tc.parent); !errors.Is(err, domain.ErrCycle) {
				t.Fatalf("err = %v, want ErrCycle", err)
			}
			if repo.parents[a] != "" {
				t.Fatal("refused link was stored")
			}
		})
	}
}

func TestSetGroupParentRefusesTooDeep(t *testing.T) {
	ctx := context.Background()
	s := NewService(newFakeRepo())
	host := chain(t, s, 3)  // levels 1..3
	moved := chain(t, s, 2) // a root with one child
	if err := s.SetGroupParent(ctx, moved[0], host[2]); !errors.Is(err, domain.ErrTooDeep) {
		t.Fatalf("subtree to levels 4-5: err = %v, want ErrTooDeep", err)
	}
	if err := s.SetGroupParent(ctx, moved[0], host[1]); err != nil {
		t.Fatalf("subtree to levels 3-4: %v", err)
	}
	if err := s.SetGroupParent(ctx, moved[0], ""); err != nil {
		t.Fatalf("back to root: %v", err)
	}
}

func TestCreateHome(t *testing.T) {
	ctx := context.Background()
	s := NewService(newFakeRepo())
	g := chain(t, s, 1)[0]
	if _, err := s.CreateHome(ctx, g); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateHome(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateHome(ctx, "missing"); !errors.Is(err, domain.ErrGroupNotFound) {
		t.Fatalf("err = %v, want ErrGroupNotFound", err)
	}
	homes, _ := s.ListHomes(ctx)
	if len(homes) != 2 || homes[0].Group != g || homes[1].Group != "" {
		t.Fatalf("homes = %+v", homes)
	}
}
