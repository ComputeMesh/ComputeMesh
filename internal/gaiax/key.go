// Package gaiax signs and publishes the credentials the Gaia-X Trust Framework
// asks for. The signing key is used on the operator's own computer only; a
// server gets nothing but the signed, public files.
package gaiax

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"time"
)

const (
	keyType    = "GAIAX ENCRYPTED KEY"
	iterations = 600_000
	// MinPassphrase is the shortest passphrase accepted for a new key.
	MinPassphrase = 12
)

func sealer(passphrase string, salt []byte) (cipher.AEAD, error) {
	k, err := pbkdf2.Key(sha256.New, passphrase, salt, iterations, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// NewKey writes an encrypted P-256 key, never over an existing one, and returns
// a certificate request for it to send to a trust service provider.
func NewKey(path, passphrase, organization, country, domain string) (csr []byte, err error) {
	if len(passphrase) < MinPassphrase {
		return nil, fmt.Errorf("the passphrase needs at least %d characters", MinPassphrase)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	random := make([]byte, 16+12)
	if _, err := rand.Read(random); err != nil {
		return nil, err
	}
	salt, nonce := random[:16], random[16:]
	gcm, err := sealer(passphrase, salt)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	err = pem.Encode(f, &pem.Block{Type: keyType, Bytes: gcm.Seal(random, nonce, der, []byte(keyType))})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	req, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject:  pkix.Name{CommonName: domain, Organization: []string{organization}, Country: []string{country}},
		DNSNames: []string{domain},
	}, key)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: req}), nil
}

// LoadKey opens a key made by NewKey.
func LoadKey(path, passphrase string) (*ecdsa.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != keyType || len(block.Bytes) < 16+12 {
		return nil, errors.New("not a key made by this tool")
	}
	gcm, err := sealer(passphrase, block.Bytes[:16])
	if err != nil {
		return nil, err
	}
	der, err := gcm.Open(nil, block.Bytes[16:28], block.Bytes[28:], []byte(keyType))
	if err != nil {
		return nil, errors.New("wrong passphrase, or the key file was changed")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, errors.New("the key is not a P-256 key")
	}
	return key, nil
}

// CheckChain makes sure the certificate chain belongs to the key, names the
// domain and is in date. Whether Gaia-X trusts its issuer is decided by them.
func CheckChain(chain []byte, key *ecdsa.PrivateKey, domain string, now time.Time) (expires time.Time, err error) {
	var certs []*x509.Certificate
	for rest := chain; ; {
		var b *pem.Block
		if b, rest = pem.Decode(rest); b == nil {
			break
		}
		if b.Type != "CERTIFICATE" {
			return expires, fmt.Errorf("the chain must hold certificates only, not a %s", b.Type)
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return expires, err
		}
		certs = append(certs, c)
	}
	if len(certs) == 0 {
		return expires, errors.New("the chain holds no certificate")
	}
	leaf := certs[0]
	if !key.PublicKey.Equal(leaf.PublicKey) {
		return expires, errors.New("the first certificate is not for this key: order the chain leaf, intermediate, root")
	}
	if err := leaf.VerifyHostname(domain); err != nil {
		return expires, err
	}
	for i, c := range certs {
		if now.Before(c.NotBefore) || now.After(c.NotAfter) {
			return expires, fmt.Errorf("certificate %d of the chain is not valid now", i+1)
		}
		if i > 0 && certs[i-1].CheckSignatureFrom(c) != nil {
			return expires, fmt.Errorf("certificate %d of the chain did not sign the one before it", i+1)
		}
	}
	return leaf.NotAfter, nil
}
