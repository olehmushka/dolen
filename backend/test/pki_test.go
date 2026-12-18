package test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// testPKI is a throwaway CA for the broker tests, made in Go so that CI
// needs no step-ca. It has the same shape as the dev CA (ADR 0007): a root,
// an intermediate that signs every leaf, and a CRL from the intermediate.
// Files live in Dir, which the test deletes.
type testPKI struct {
	t   *testing.T
	Dir string

	root, inter       *x509.Certificate
	rootKey, interKey *ecdsa.PrivateKey
	serial            int64
}

func newTestPKI(t *testing.T) *testPKI {
	t.Helper()
	p := &testPKI{t: t, Dir: t.TempDir(), serial: 1}
	p.root, p.rootKey = p.newCA("Test root CA", nil, nil)
	p.inter, p.interKey = p.newCA("Test intermediate CA", p.root, p.rootKey)
	p.writePEM("root_ca.crt", "CERTIFICATE", p.root.Raw)
	p.writePEM("ca-chain.crt", "CERTIFICATE", p.inter.Raw, p.root.Raw)
	return p
}

func (p *testPKI) nextSerial() *big.Int {
	p.serial++
	return big.NewInt(p.serial)
}

func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// newCA makes a CA certificate, self-signed when parent is nil.
func (p *testPKI) newCA(cn string, parent *x509.Certificate, parentKey *ecdsa.PrivateKey) (*x509.Certificate, *ecdsa.PrivateKey) {
	p.t.Helper()
	key := newKey(p.t)
	tmpl := &x509.Certificate{
		SerialNumber:          p.nextSerial(),
		Subject:               pkix.Name{CommonName: cn},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	if parent == nil {
		parent, parentKey = tmpl, key
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, parentKey)
	if err != nil {
		p.t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		p.t.Fatal(err)
	}
	return c, key
}

// leaf is one issued certificate and its files.
type leaf struct {
	Cert     *x509.Certificate
	CertFile string // leaf, then the intermediate
	KeyFile  string
}

// Issue makes a leaf certificate with common name cn, signed by the
// intermediate, for both server and client use. The broker needs
// localhost and loopback names; clients ignore them.
func (p *testPKI) Issue(cn string) leaf {
	p.t.Helper()
	return p.issue(cn, p.inter, p.interKey, filepath.Join(p.Dir, cn))
}

// IssueFromOtherCA makes a leaf with common name cn from a CA the broker does
// not trust.
func (p *testPKI) IssueFromOtherCA(cn string) leaf {
	p.t.Helper()
	other, otherKey := p.newCA("Other CA", nil, nil)
	return p.issue(cn, other, otherKey, filepath.Join(p.Dir, "other-"+cn))
}

func (p *testPKI) issue(cn string, ca *x509.Certificate, caKey *ecdsa.PrivateKey, base string) leaf {
	p.t.Helper()
	key := newKey(p.t)
	tmpl := &x509.Certificate{
		SerialNumber: p.nextSerial(),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		DNSNames:     []string{"localhost", "mosquitto"},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		p.t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		p.t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		p.t.Fatal(err)
	}
	return leaf{
		Cert:     c,
		CertFile: p.writePEM(filepath.Base(base)+".crt", "CERTIFICATE", der, ca.Raw),
		KeyFile:  p.writePEM(filepath.Base(base)+".key", "PRIVATE KEY", keyDER),
	}
}

// CRL returns a PEM CRL from the intermediate that lists the given
// certificates. number must grow with each new CRL.
func (p *testPKI) CRL(number int64, revoked ...*x509.Certificate) []byte {
	p.t.Helper()
	entries := make([]x509.RevocationListEntry, 0, len(revoked))
	for _, c := range revoked {
		entries = append(entries, x509.RevocationListEntry{SerialNumber: c.SerialNumber, RevocationTime: time.Now()})
	}
	der, err := x509.CreateRevocationList(rand.Reader, &x509.RevocationList{
		Number:                    big.NewInt(number),
		ThisUpdate:                time.Now().Add(-time.Minute),
		NextUpdate:                time.Now().Add(24 * time.Hour),
		RevokedCertificateEntries: entries,
	}, p.inter, p.interKey)
	if err != nil {
		p.t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "X509 CRL", Bytes: der})
}

// ClientTLS is the TLS config of an MQTT client that trusts the test root
// and presents l. It always sends l, even when the broker asks for another
// issuer, so a certificate from another CA reaches the broker's check.
func (p *testPKI) ClientTLS(l leaf) *tls.Config {
	p.t.Helper()
	cfg := p.trustOnly()
	pair, err := tls.LoadX509KeyPair(l.CertFile, l.KeyFile)
	if err != nil {
		p.t.Fatal(err)
	}
	cfg.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &pair, nil }
	return cfg
}

// trustOnly is a client TLS config with no client certificate.
func (p *testPKI) trustOnly() *tls.Config {
	roots := x509.NewCertPool()
	roots.AddCert(p.root)
	return &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
}

func (p *testPKI) writePEM(name, typ string, ders ...[]byte) string {
	p.t.Helper()
	var out []byte
	for _, der := range ders {
		out = append(out, pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der})...)
	}
	path := filepath.Join(p.Dir, name)
	if err := os.WriteFile(path, out, 0o600); err != nil {
		p.t.Fatal(err)
	}
	return path
}
