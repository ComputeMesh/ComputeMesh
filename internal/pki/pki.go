// Package pki issues the certificates that encrypt and authenticate agent
// connections: a private authority, the server's certificate and one
// certificate per machine.
package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

const year = 365 * 24 * time.Hour

type CA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

func block(kind string, der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der})
}

func decode(data []byte) []byte {
	if b, _ := pem.Decode(data); b != nil {
		return b.Bytes
	}
	return nil
}

func newKey() (*ecdsa.PrivateKey, []byte, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	der, err := x509.MarshalECPrivateKey(k)
	return k, block("EC PRIVATE KEY", der), err
}

func template(name string, life time.Duration) (*x509.Certificate, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	return &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(life)}, err
}

// Load reads the authority from dir, creating it the first time.
func Load(dir string) (*CA, error) {
	certPath, keyPath := filepath.Join(dir, "ca.crt"), filepath.Join(dir, "ca.key")
	certPEM, err := os.ReadFile(certPath)
	if errors.Is(err, os.ErrNotExist) {
		key, keyPEM, err := newKey()
		if err != nil {
			return nil, err
		}
		t, err := template("ComputeMesh agent authority", 10*year)
		if err != nil {
			return nil, err
		}
		t.IsCA, t.BasicConstraintsValid, t.KeyUsage = true, true, x509.KeyUsageCertSign
		der, err := x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
			return nil, err
		}
		if err := os.WriteFile(certPath, block("CERTIFICATE", der), 0o644); err != nil {
			return nil, err
		}
		cert, err := x509.ParseCertificate(der)
		return &CA{cert, key}, err
	} else if err != nil {
		return nil, err
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(decode(certPEM))
	if err != nil {
		return nil, err
	}
	key, err := x509.ParseECPrivateKey(decode(keyPEM))
	return &CA{cert, key}, err
}

func fingerprint(der []byte) string {
	h := sha256.Sum256(der)
	return hex.EncodeToString(h[:])
}

// Hash identifies the authority in the command that adds a machine.
func (c *CA) Hash() string { return fingerprint(c.cert.Raw) }

func (c *CA) PEM() []byte { return block("CERTIFICATE", c.cert.Raw) }

// Server is the TLS setup of the agent port, valid for the given names and
// addresses. A client certificate is checked when sent; handlers require it.
func (c *CA) Server(hosts []string) (*tls.Config, error) {
	key, _, err := newKey()
	if err != nil {
		return nil, err
	}
	t, err := template(hosts[0], time.Until(c.cert.NotAfter))
	if err != nil {
		return nil, err
	}
	t.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			t.IPAddresses = append(t.IPAddresses, ip)
		} else {
			t.DNSNames = append(t.DNSNames, h)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, t, c.cert, &key.PublicKey, c.key)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	pool.AddCert(c.cert)
	return &tls.Config{MinVersion: tls.VersionTLS13, ClientCAs: pool, ClientAuth: tls.VerifyClientCertIfGiven,
		// The authority is sent too, so a new agent can check its fingerprint.
		Certificates: []tls.Certificate{{Certificate: [][]byte{der, c.cert.Raw}, PrivateKey: key}}}, nil
}

// Request makes a machine's private key, which never leaves it, and the
// request to have it signed.
func Request() (csrPEM, keyPEM []byte, err error) {
	key, keyPEM, err := newKey()
	if err != nil {
		return nil, nil, err
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, key)
	return block("CERTIFICATE REQUEST", der), keyPEM, err
}

// NewKey makes a private key.
func NewKey() ([]byte, error) {
	_, keyPEM, err := newKey()
	return keyPEM, err
}

// RequestName asks for a certificate for name, for a key made by NewKey.
func RequestName(keyPEM []byte, name string) ([]byte, error) {
	key, err := x509.ParseECPrivateKey(decode(keyPEM))
	if err != nil {
		return nil, err
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{DNSNames: []string{name}}, key)
	return block("CERTIFICATE REQUEST", der), err
}

// Check reports whether a request is well formed.
func Check(csrPEM []byte) (*x509.CertificateRequest, error) {
	csr, err := x509.ParseCertificateRequest(decode(csrPEM))
	if err != nil {
		return nil, err
	}
	return csr, csr.CheckSignature()
}

// Sign issues a client certificate. The name is chosen here, never by the request.
func (c *CA) Sign(csr *x509.CertificateRequest, name string) ([]byte, error) {
	t, err := template(name, 5*year)
	if err != nil {
		return nil, err
	}
	t.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	der, err := x509.CreateCertificate(rand.Reader, t, c.cert, csr.PublicKey, c.key)
	return block("CERTIFICATE", der), err
}

// Pinned trusts the server only if its authority has this fingerprint. It is
// used once, to enroll, before the machine has the authority's certificate.
func Pinned(hash string) *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13,
		// Verification is done below, against the fingerprint.
		InsecureSkipVerify: true,
		VerifyConnection: func(s tls.ConnectionState) error {
			for _, ca := range s.PeerCertificates[1:] {
				if fingerprint(ca.Raw) != hash {
					continue
				}
				pool := x509.NewCertPool()
				pool.AddCert(ca)
				_, err := s.PeerCertificates[0].Verify(x509.VerifyOptions{Roots: pool, DNSName: s.ServerName})
				return err
			}
			return errors.New("the server's certificate does not match -ca-hash")
		},
	}
}

// Client trusts only this authority and presents the machine's certificate.
func Client(caPEM, certPEM, keyPEM []byte) (*tls.Config, error) {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("bad authority certificate")
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	return &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: pool, Certificates: []tls.Certificate{cert}}, err
}
