// Package cert obtains and renews the server's TLS certificate: a Let's
// Encrypt certificate for the public IP (short-lived profile), with a
// self-signed fallback when ACME is not reachable.
package cert

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/go-acme/lego/v4/certcrypto"
	"github.com/go-acme/lego/v4/certificate"
	"github.com/go-acme/lego/v4/challenge/http01"
	"github.com/go-acme/lego/v4/lego"
	"github.com/go-acme/lego/v4/registration"
)

const (
	ModeACME = "acme"
	ModeSelf = "self"
)

// Manager owns the certificate files in Dir and serves them to the panel.
type Manager struct {
	Dir     string
	IP      string
	CADir   string // ACME directory URL; empty = Let's Encrypt production
	HTTP01  string // listen address for the HTTP-01 challenge, default ":80"
	mu      sync.RWMutex
	current *tls.Certificate
}

func (m *Manager) CertPath() string { return filepath.Join(m.Dir, "fullchain.pem") }
func (m *Manager) KeyPath() string  { return filepath.Join(m.Dir, "privkey.pem") }
func (m *Manager) metaPath() string { return filepath.Join(m.Dir, "meta.json") }

type Meta struct {
	Mode     string    `json:"mode"`
	NotAfter time.Time `json:"not_after"`
	Issued   time.Time `json:"issued"`
	LastErr  string    `json:"last_error,omitempty"`
}

func (m *Manager) Meta() Meta {
	var meta Meta
	b, err := os.ReadFile(m.metaPath())
	if err == nil {
		_ = json.Unmarshal(b, &meta)
	}
	return meta
}

func (m *Manager) writeMeta(meta Meta) {
	b, _ := json.MarshalIndent(meta, "", "  ")
	_ = os.WriteFile(m.metaPath(), b, 0o600)
}

// Load reads the certificate files into memory for GetCertificate.
func (m *Manager) Load() error {
	c, err := tls.LoadX509KeyPair(m.CertPath(), m.KeyPath())
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.current = &c
	m.mu.Unlock()
	return nil
}

func (m *Manager) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.current == nil {
		return nil, errors.New("no certificate loaded")
	}
	return m.current, nil
}

// NeedsRenewal is true when there is no certificate, it is self-signed, or
// less than half of its lifetime is left.
func (m *Manager) NeedsRenewal(now time.Time) bool {
	meta := m.Meta()
	if meta.Mode != ModeACME || meta.NotAfter.IsZero() {
		return true
	}
	life := meta.NotAfter.Sub(meta.Issued)
	return now.After(meta.Issued.Add(life / 2))
}

func writeFiles(dir string, certPEM, keyPEM []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for name, data := range map[string][]byte{"fullchain.pem": certPEM, "privkey.pem": keyPEM} {
		tmp := filepath.Join(dir, name+".tmp")
		if err := os.WriteFile(tmp, data, 0o600); err != nil {
			return err
		}
		if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

// SelfSigned writes a 10-year self-signed certificate for the IP.
func (m *Manager) SelfSigned(reason string) error {
	certPEM, keyPEM, notAfter, err := SelfSignedPEM(m.IP)
	if err != nil {
		return err
	}
	if err := writeFiles(m.Dir, certPEM, keyPEM); err != nil {
		return err
	}
	m.writeMeta(Meta{Mode: ModeSelf, NotAfter: notAfter, Issued: time.Now(), LastErr: reason})
	return m.Load()
}

func SelfSignedPEM(host string) (certPEM, keyPEM []byte, notAfter time.Time, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, notAfter, err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	notAfter = time.Now().AddDate(10, 0, 0)
	tpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: host},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	if ip := net.ParseIP(host); ip != nil {
		tpl.IPAddresses = []net.IP{ip}
	} else {
		tpl.DNSNames = []string{host}
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, notAfter, err
	}
	kb, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, notAfter, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), notAfter, nil
}

type acmeUser struct {
	key crypto.PrivateKey
	reg *registration.Resource
}

func (u *acmeUser) GetEmail() string                        { return "" }
func (u *acmeUser) GetRegistration() *registration.Resource { return u.reg }
func (u *acmeUser) GetPrivateKey() crypto.PrivateKey        { return u.key }

func (m *Manager) accountKey() (crypto.PrivateKey, error) {
	p := filepath.Join(m.Dir, "account.key")
	if b, err := os.ReadFile(p); err == nil {
		if blk, _ := pem.Decode(b); blk != nil {
			return x509.ParseECPrivateKey(blk.Bytes)
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	kb, _ := x509.MarshalECPrivateKey(key)
	if err := os.MkdirAll(m.Dir, 0o700); err != nil {
		return nil, err
	}
	return key, os.WriteFile(p, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600)
}

// ObtainACME requests an IP certificate from Let's Encrypt using HTTP-01 on
// port 80 and writes it to Dir. Port 80 must be free while this runs.
func (m *Manager) ObtainACME() error {
	key, err := m.accountKey()
	if err != nil {
		return err
	}
	user := &acmeUser{key: key}
	cfg := lego.NewConfig(user)
	// IP identifiers must be in the SAN extension only.
	cfg.Certificate.DisableCommonName = true
	if m.CADir != "" {
		cfg.CADirURL = m.CADir
	}
	cfg.Certificate.KeyType = certcrypto.EC256 // gitleaks:allow (key type constant, not a secret)
	client, err := lego.NewClient(cfg)
	if err != nil {
		return err
	}
	host, port := "", "80"
	if m.HTTP01 != "" {
		if h, p, err := net.SplitHostPort(m.HTTP01); err == nil {
			host, port = h, p
		}
	}
	if err := client.Challenge.SetHTTP01Provider(http01.NewProviderServer(host, port)); err != nil {
		return err
	}
	reg, err := client.Registration.Register(registration.RegisterOptions{TermsOfServiceAgreed: true})
	if err != nil {
		return fmt.Errorf("acme register: %w", err)
	}
	user.reg = reg
	res, err := client.Certificate.Obtain(certificate.ObtainRequest{
		Domains: []string{m.IP},
		Bundle:  true,
		Profile: "shortlived",
	})
	if err != nil {
		return fmt.Errorf("acme obtain: %w", err)
	}
	blk, _ := pem.Decode(res.Certificate)
	if blk == nil {
		return errors.New("acme returned no certificate")
	}
	leaf, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		return err
	}
	if err := writeFiles(m.Dir, res.Certificate, res.PrivateKey); err != nil {
		return err
	}
	m.writeMeta(Meta{Mode: ModeACME, NotAfter: leaf.NotAfter, Issued: leaf.NotBefore})
	return m.Load()
}

// Ensure makes sure a usable certificate exists. It tries ACME when renewal
// is due and falls back to (or keeps) a self-signed certificate on failure.
// changed reports whether new files were written.
func (m *Manager) Ensure(now time.Time) (changed bool, err error) {
	if !m.NeedsRenewal(now) {
		return false, m.Load()
	}
	aerr := m.ObtainACME()
	if aerr == nil {
		return true, nil
	}
	meta := m.Meta()
	// Keep a still-valid ACME certificate rather than downgrading.
	if meta.Mode == ModeACME && now.Before(meta.NotAfter) {
		meta.LastErr = aerr.Error()
		m.writeMeta(meta)
		return false, m.Load()
	}
	if meta.Mode == ModeSelf && m.Load() == nil {
		meta.LastErr = aerr.Error()
		m.writeMeta(meta)
		return false, aerr
	}
	if err := m.SelfSigned(aerr.Error()); err != nil {
		return false, errors.Join(aerr, err)
	}
	return true, aerr
}
