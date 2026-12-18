package test

import (
	"context"
	"crypto/tls"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"
	"github.com/testcontainers/testcontainers-go"

	"github.com/olehmushka/dolen/backend/internal/devices"
	"github.com/olehmushka/dolen/backend/internal/telemetry"
)

// The broker tests check ADR 0007 "Broker" on the deployed Mosquitto config
// and ACL: mTLS only, one hub per topic tree, no reads for devices, and
// revocation through the CRL.

// refuseWithin dials with tlsCfg and fails the test if the broker accepts
// the client within d, or if the last connect error does not contain want
// (the TLS alert, so a refusal for another reason fails the test).
func refuseWithin(t *testing.T, br *testBroker, tlsCfg *tls.Config, clientID, want string, d time.Duration) {
	t.Helper()
	var last atomic.Value
	cm, err := dial(t, br, tlsCfg, clientID, func(c *autopaho.ClientConfig) {
		c.OnConnectError = func(err error) { last.Store(err) }
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	if err := cm.AwaitConnection(ctx); err == nil {
		t.Fatalf("%s: broker accepted the client", clientID)
	}
	e, _ := last.Load().(error)
	if e == nil || !strings.Contains(e.Error(), want) {
		t.Fatalf("%s: connect error %v, want it to contain %q", clientID, e, want)
	}
	t.Logf("%s refused: %v", clientID, e)
}

func TestBrokerRefusesNoCert(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	br := startMosquitto(t)
	refuseWithin(t, br, br.PKI.trustOnly(), "no-cert", "certificate required", 3*time.Second)
}

func TestBrokerRefusesOtherCA(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	br := startMosquitto(t)
	// Same common name as a real hub: only the issuer differs.
	refuseWithin(t, br, br.PKI.ClientTLS(br.PKI.IssueFromOtherCA(hubID)), "other-ca", "unknown certificate authority", 3*time.Second)
	// Control: a certificate from the right CA connects.
	newPublisher(t, br)
}

// subscribeAll connects as svc-backend, subscribes to every v0 topic and
// sends each received topic and payload to the returned channel.
func subscribeAll(t *testing.T, br *testBroker) <-chan paho.PublishReceived {
	t.Helper()
	got := make(chan paho.PublishReceived, 100)
	cm, err := dial(t, br, br.PKI.ClientTLS(br.PKI.Issue("svc-backend")), "dolen-it-watch", func(c *autopaho.ClientConfig) {
		c.OnPublishReceived = []func(paho.PublishReceived) (bool, error){func(pr paho.PublishReceived) (bool, error) {
			got <- pr
			return true, nil
		}}
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := cm.AwaitConnection(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := cm.Subscribe(ctx, &paho.Subscribe{Subscriptions: []paho.SubscribeOptions{{Topic: "dolen/v0/+/#", QoS: 1}}}); err != nil {
		t.Fatalf("svc-backend subscribe: %v", err)
	}
	return got
}

// TestHubCannotPublishToOtherHub: hub A's certificate cannot publish below
// hub B's hub_id, even with a valid payload for hub B, and nothing reaches
// the backend or Postgres. Hub A's own topic still works.
func TestHubCannotPublishToOtherHub(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	dsn := startPostgres(t)
	br := startMosquitto(t)
	b := startBackend(t, dsn, br, nil, devices.Module, telemetry.Module)
	seedHub(t, b.Pool, hubBID)
	watch := subscribeAll(t, br)
	hubA := newPublisher(t, br)
	awaitIngest(t, hubA, b.Pool)

	forged := newMsgID(t)
	payload := strings.ReplaceAll(heartbeat(forged), hubID, hubBID)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := hubA.Publish(ctx, &paho.Publish{Topic: "dolen/v0/" + hubBID + "/heartbeat", QoS: 1, Payload: []byte(payload)})
	if err == nil {
		t.Fatalf("publish to hub B's topic acknowledged: reason code %d", resp.ReasonCode)
	}
	if resp == nil || resp.ReasonCode != 0x87 { // MQTT 5 "Not authorized"
		t.Fatalf("publish to hub B's topic: %v, want PUBACK reason 0x87", err)
	}

	// Control: hub A's own topic. Delivery keeps order, so once it arrives,
	// the forged message would have arrived before it.
	control := newMsgID(t)
	publish(t, hubA, "dolen/v0/"+hubID+"/heartbeat", heartbeat(control))
	deadline := time.After(30 * time.Second)
	for done := false; !done; {
		select {
		case pr := <-watch:
			if strings.Contains(string(pr.Packet.Payload), forged) {
				t.Fatalf("svc-backend received the forged message on %s", pr.Packet.Topic)
			}
			done = strings.Contains(string(pr.Packet.Payload), control)
		case <-deadline:
			t.Fatal("control message never reached svc-backend")
		}
	}
	waitFor(t, "control heartbeat stored", 30*time.Second, func() bool {
		return count(t, b.Pool, "SELECT count(*) FROM heartbeats WHERE msg_id = $1", control) == 1
	})
	if n := count(t, b.Pool, "SELECT count(*) FROM heartbeats WHERE msg_id = $1 OR hub_id = $2", forged, hubBID); n != 0 {
		t.Fatalf("%d rows for the forged message", n)
	}
}

// TestDeviceCannotSubscribe: a hub may subscribe, but the broker sends it
// nothing, not even its own messages (ADR 0007: no device reads).
func TestDeviceCannotSubscribe(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	br := startMosquitto(t)
	var got atomic.Int32
	cm, err := dial(t, br, br.PKI.ClientTLS(br.PKI.Issue(hubID)), "dolen-it-reader", func(c *autopaho.ClientConfig) {
		c.OnPublishReceived = []func(paho.PublishReceived) (bool, error){func(paho.PublishReceived) (bool, error) {
			got.Add(1)
			return true, nil
		}}
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := cm.AwaitConnection(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := cm.Subscribe(ctx, &paho.Subscribe{Subscriptions: []paho.SubscribeOptions{
		{Topic: "dolen/v0/+/#", QoS: 1}, {Topic: "dolen/v0/" + hubID + "/#", QoS: 1}, {Topic: "#", QoS: 1},
	}}); err != nil {
		t.Logf("subscribe refused: %v", err)
	}
	watch := subscribeAll(t, br)
	pubB := newClient(t, br, br.PKI.ClientTLS(br.PKI.Issue(hubBID)), "dolen-it-hub-b")
	publish(t, pubB, "dolen/v0/"+hubBID+"/heartbeat", strings.ReplaceAll(heartbeat(newMsgID(t)), hubID, hubBID))
	publish(t, cm, "dolen/v0/"+hubID+"/heartbeat", heartbeat(newMsgID(t)))
	// svc-backend got both, so the broker has routed them.
	for range 2 {
		select {
		case <-watch:
		case <-time.After(30 * time.Second):
			t.Fatal("svc-backend did not receive the messages")
		}
	}
	time.Sleep(time.Second)
	if n := got.Load(); n != 0 {
		t.Fatalf("a device received %d messages", n)
	}
}

// TestRevokedCertRefused: after the broker loads a CRL that lists a client
// certificate, the client cannot connect. It records what a reload (SIGHUP)
// does and what needs a restart (ADR 0007 "Renewal and revocation", item 5).
func TestRevokedCertRefused(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()
	br := startMosquitto(t)
	victim := br.PKI.Issue(hubBID)
	victimTLS := br.PKI.ClientTLS(victim)

	var drops atomic.Int32
	session, err := dial(t, br, victimTLS, "dolen-it-victim", func(c *autopaho.ClientConfig) {
		c.OnConnectionDown = func() bool { drops.Add(1); return true }
	})
	if err != nil {
		t.Fatal(err)
	}
	actx, acancel := context.WithTimeout(ctx, 30*time.Second)
	defer acancel()
	if err := session.AwaitConnection(actx); err != nil {
		t.Fatalf("victim connect before revocation: %v", err)
	}
	newPublisher(t, br) // a hub that is not revoked

	// Revoke: write the CRL that lists the victim, then reload.
	if err := br.Ctr.CopyToContainer(ctx, br.PKI.CRL(2, victim.Cert), "/dolen/crl/crl.pem", 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, err := br.Ctr.Exec(ctx, []string{"kill", "-HUP", "1"}); err != nil || code != 0 {
		t.Fatalf("SIGHUP: exit %d, %v", code, err)
	}
	time.Sleep(2 * time.Second)

	refuseWithin(t, br, victimTLS, "dolen-it-victim-new", "revoked certificate", 3*time.Second)
	sessionDropped := drops.Load() > 0
	t.Logf("after reload, the open session of the revoked certificate dropped: %v", sessionDropped)

	// A restart drops every session, so it drops the revoked one too. The
	// host port may change, so check with new clients only.
	if err := br.Ctr.Stop(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := br.Ctr.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if br.URL, err = br.Ctr.PortEndpoint(ctx, "8883/tcp", "tls"); err != nil {
		t.Fatal(err)
	}
	refuseWithin(t, br, victimTLS, "dolen-it-victim-restart", "revoked certificate", 3*time.Second)
	newPublisher(t, br) // other hubs connect again
}
