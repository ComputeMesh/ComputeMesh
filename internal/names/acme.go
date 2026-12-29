package names

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"golang.org/x/crypto/acme"
)

type issuer struct {
	mu     sync.Mutex // one certificate at a time
	client *acme.Client
}

// Authority says who issues certificates: an ACME directory ("" is Let's Encrypt)
// and the file that holds this server's account key, made on first use.
func (z *Zone) Authority(directory, keyFile string, client *http.Client) error {
	raw, err := os.ReadFile(keyFile)
	if errors.Is(err, os.ErrNotExist) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return err
		}
		der, err := x509.MarshalECPrivateKey(key)
		if err != nil {
			return err
		}
		raw = pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})
		if err := errors.Join(os.MkdirAll(filepath.Dir(keyFile), 0o700), os.WriteFile(keyFile, raw, 0o600)); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return fmt.Errorf("%s holds no key", keyFile)
	}
	key, err := x509.ParseECPrivateKey(block.Bytes)
	if err != nil {
		return err
	}
	if directory == "" {
		directory = acme.LetsEncryptURL
	}
	z.acme.client = &acme.Client{Key: crypto.Signer(key), DirectoryURL: directory, HTTPClient: client, UserAgent: "computemesh"}
	return nil
}

// CheckRequest accepts only a request for exactly this machine's wildcard name.
func (z *Zone) CheckRequest(csr *x509.CertificateRequest, node int64) error {
	if !slices.Equal(csr.DNSNames, []string{z.Wildcard(node)}) || csr.Subject.String() != "" ||
		len(csr.IPAddresses)+len(csr.EmailAddresses)+len(csr.URIs) > 0 {
		return errors.New("the request is not for this machine's name")
	}
	if key, ok := csr.PublicKey.(*ecdsa.PublicKey); !ok || key.Curve != elliptic.P256() {
		return errors.New("the request needs a P-256 key")
	}
	return nil
}

// Issue gets a certificate for a request that CheckRequest accepted. It proves
// that the domain is ours by answering a DNS question from the authority.
func (z *Zone) Issue(ctx context.Context, csr *x509.CertificateRequest, node int64) (string, error) {
	if err := z.CheckRequest(csr, node); err != nil {
		return "", err
	}
	z.acme.mu.Lock()
	defer z.acme.mu.Unlock()
	c := z.acme.client
	if _, err := c.Register(ctx, &acme.Account{}, acme.AcceptTOS); err != nil && !errors.Is(err, acme.ErrAccountAlreadyExists) {
		return "", fmt.Errorf("certificate account: %w", err)
	}
	order, err := c.AuthorizeOrder(ctx, acme.DomainIDs(z.Wildcard(node)))
	if err != nil {
		return "", err
	}
	for _, at := range order.AuthzURLs {
		if err := z.prove(ctx, c, at, node); err != nil {
			return "", err
		}
	}
	at := order.URI
	if order, err = c.WaitOrder(ctx, at); err != nil {
		return "", err
	}
	chain, _, err := c.CreateOrderCert(ctx, order.FinalizeURL, csr.Raw, true)
	if err != nil {
		// Some authorities do not repeat the order's address in their answer, which
		// that call needs while the certificate is being made.
		done, werr := c.WaitOrder(ctx, at)
		if werr != nil || done.CertURL == "" {
			return "", errors.Join(err, werr)
		}
		if chain, err = c.FetchCert(ctx, done.CertURL, true); err != nil {
			return "", err
		}
	}
	var out strings.Builder
	for _, der := range chain {
		if err := pem.Encode(&out, &pem.Block{Type: "CERTIFICATE", Bytes: der}); err != nil {
			return "", err
		}
	}
	return out.String(), nil
}

func (z *Zone) prove(ctx context.Context, c *acme.Client, at string, node int64) error {
	a, err := c.GetAuthorization(ctx, at)
	if err != nil || a.Status == acme.StatusValid {
		return err
	}
	i := slices.IndexFunc(a.Challenges, func(c *acme.Challenge) bool { return c.Type == "dns-01" })
	if i < 0 {
		return errors.New("the certificate authority offers no DNS challenge")
	}
	value, err := c.DNS01ChallengeRecord(a.Challenges[i].Token)
	if err != nil {
		return err
	}
	name := "_acme-challenge." + z.machine(node)
	z.challenge(name, value, true)
	defer z.challenge(name, "", false)
	if _, err := c.Accept(ctx, a.Challenges[i]); err != nil {
		return err
	}
	_, err = c.WaitAuthorization(ctx, a.URI)
	return err
}
