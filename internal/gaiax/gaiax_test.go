package gaiax

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// selfSigned stands in for the certificate of a trust service provider.
func selfSigned(t *testing.T, key *ecdsa.PrivateKey, domain string) []byte {
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{domain}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func TestCredentials(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "signing.key")
	const passphrase = "a long test passphrase"
	if _, err := NewKey(path, "short", "o", "DE", "example.com"); err == nil {
		t.Fatal("a short passphrase was accepted")
	}
	csr, err := NewKey(path, passphrase, "Example", "DE", "example.com")
	if err != nil || !strings.Contains(string(csr), "CERTIFICATE REQUEST") {
		t.Fatal(err)
	}
	if _, err := NewKey(path, passphrase, "Example", "DE", "example.com"); err == nil {
		t.Fatal("the key was overwritten")
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatal("key mode ", info.Mode())
	}
	if _, err := LoadKey(path, "another passphrase!"); err == nil {
		t.Fatal("opened with the wrong passphrase")
	}
	key, err := LoadKey(path, passphrase)
	if err != nil {
		t.Fatal(err)
	}
	chain := selfSigned(t, key, "example.com")
	if _, err := CheckChain(chain, key, "example.com", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckChain(chain, key, "other.example", time.Now()); err == nil {
		t.Fatal("a certificate for another domain passed")
	}
	if _, err := CheckChain(chain, key, "example.com", time.Now().Add(2*time.Hour)); err == nil {
		t.Fatal("an expired certificate passed")
	}

	var c Config
	if err := c.Check(); err == nil {
		t.Fatal("an empty config passed")
	}
	c.Domain, c.Context = "example.com", "https://w3id.org/gaia-x/2.5.0#"
	c.Company.Name, c.Company.Country, c.Company.Street, c.Company.City, c.Company.PostalCode = "Example", "DE", "Street 1", "Town", "12345"
	c.Company.NumberType, c.Company.Number = "vat-id", "DE123456789"
	c.GaiaXTermsHash = strings.Repeat("a", 64)
	c.Service.Name, c.Service.Description, c.Service.TermsURL, c.Service.TermsFile = "S", "D", "https://example.com/terms", "terms.txt"
	c.Service.Version, c.Service.Provision, c.Service.ContactURL, c.Service.ContactEmail = "1", "public", "https://example.com/contact", "office@example.com"
	c.Service.PrivacyURL, c.Service.PortabilityURL, c.Service.PricingURL = "https://example.com/privacy", "https://example.com/export", "https://example.com/pricing"
	c.Service.Deletion, c.Service.DeletedWithin = []string{"Deleted by the operator"}, "REPLACE"
	if err := c.Check(); err == nil || err.Error() != "fill in: service.deletion_timeframe" {
		t.Fatal("a placeholder passed: ", err)
	}
	c.Service.DeletedWithin = "as agreed"
	if err := c.Check(); err != nil {
		t.Fatal(err)
	}
	// GAIAX_DUMP writes the unsigned credentials, to check them against the official shapes.
	if out := os.Getenv("GAIAX_DUMP"); out != "" {
		for name, credential := range c.Credentials([]byte("terms"), time.Now()) {
			data, err := json.Marshal(credential)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(out, name+".json"), data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	var tokens []string
	for name, credential := range c.Credentials([]byte("terms"), time.Now()) {
		signed, err := c.Sign(key, "vc", credential)
		if err != nil {
			t.Fatal(err)
		}
		payload, err := Verify(signed, &key.PublicKey)
		if err != nil || !strings.Contains(string(payload), c.URL(name)) {
			t.Fatal(name, err)
		}
		if _, err := Verify(signed[:len(signed)-4]+"AAAA", &key.PublicKey); err == nil {
			t.Fatal("a changed signature passed")
		}
		tokens = append(tokens, signed)
	}
	presentation, err := c.Presentation(key, tokens)
	if err != nil {
		t.Fatal(err)
	}

	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/registration-numbers/vat-id/DE123456789" && r.URL.Query().Get("vcId") != "":
			_, _ = io.WriteString(w, "a.b.c")
		case r.URL.Path == "/api/credential-offers/standard-compliance" && r.Header.Get("Content-Type") == "application/vp+jwt":
			_, _ = io.WriteString(w, `{"error":"no"}`)
		default:
			http.Error(w, "nothing here", http.StatusNotFound)
		}
	}))
	defer service.Close()
	clearing := Clearing{service.URL, service.URL}
	if got, err := clearing.Number(context.Background(), c); err != nil || got != "a.b.c" {
		t.Fatal(got, err)
	}
	if _, err := clearing.Comply(context.Background(), c, presentation); err == nil {
		t.Fatal("an answer that is no credential was accepted")
	}

	// Only the listed public files are served, and never a key.
	did, err := c.DIDDocument(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	secret, _ := os.ReadFile(path)
	for name, data := range map[string][]byte{"did.json": did, "signing.key": secret, LegalPersonFile: secret, "config.json": []byte("{}")} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	served := Publish(dir)
	for address, want := range map[string]int{"/.well-known/did.json": 200, "/gaia-x/signing.key": 404, "/gaia-x/config.json": 404,
		"/gaia-x/" + LegalPersonFile: 404, "/gaia-x/../signing.key": 404} {
		w := httptest.NewRecorder()
		served.ServeHTTP(w, httptest.NewRequest("GET", address, nil))
		if w.Code != want {
			t.Error(address, w.Code)
		}
	}
}
