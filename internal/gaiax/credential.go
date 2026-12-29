package gaiax

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const credentialsContext = "https://www.w3.org/ns/credentials/v2"

// Config is what the operator states about the company and the service. Every
// value ends up in public files.
type Config struct {
	Domain  string `json:"domain"`  // where the files are published, e.g. example.com
	Context string `json:"context"` // the Gaia-X ontology release
	Company struct {
		Name       string `json:"name"`
		Country    string `json:"country"` // two letters
		Street     string `json:"street"`
		City       string `json:"city"`
		PostalCode string `json:"postal_code"`
		NumberType string `json:"number_type"` // vat-id, lei-code or eori
		Number     string `json:"number"`
	} `json:"company"`
	// GaiaXTermsHash identifies the Gaia-X terms the company accepts. Copy it
	// from the current Gaia-X registry; never guess it.
	GaiaXTermsHash string `json:"gaiax_terms_hash"`
	Service        struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		TermsURL    string `json:"terms_url"`
		TermsFile   string `json:"terms_file"` // a local copy of the same document, to fingerprint
		// Extra adds or replaces properties of the service offering.
		Extra map[string]any `json:"extra,omitempty"`
	} `json:"service"`
}

var (
	hostname = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	country  = regexp.MustCompile(`^[A-Z]{2}$`)
	number   = regexp.MustCompile(`^[A-Za-z0-9-]{4,40}$`)
	sha      = regexp.MustCompile(`^[0-9a-f]{64}([0-9a-f]{64})?$`)
)

// Check reports everything that is missing, so it can be fixed in one go.
func (c Config) Check() error {
	var wrong []string
	need := func(ok bool, what string) {
		if !ok {
			wrong = append(wrong, what)
		}
	}
	filled := func(s string) bool { return strings.TrimSpace(s) != "" && !strings.Contains(s, "REPLACE") }
	need(hostname.MatchString(c.Domain), "domain")
	need(strings.HasPrefix(c.Context, "https://"), "context")
	need(filled(c.Company.Name), "company.name")
	need(country.MatchString(c.Company.Country), "company.country")
	need(filled(c.Company.Street), "company.street")
	need(filled(c.Company.City), "company.city")
	need(filled(c.Company.PostalCode), "company.postal_code")
	need(c.Company.NumberType == "vat-id" || c.Company.NumberType == "lei-code" || c.Company.NumberType == "eori", "company.number_type")
	need(number.MatchString(c.Company.Number) && filled(c.Company.Number), "company.number")
	need(sha.MatchString(c.GaiaXTermsHash), "gaiax_terms_hash")
	need(filled(c.Service.Name), "service.name")
	need(filled(c.Service.Description), "service.description")
	u, err := url.Parse(c.Service.TermsURL)
	need(err == nil && u.Scheme == "https" && filled(c.Service.TermsURL), "service.terms_url")
	need(filled(c.Service.TermsFile), "service.terms_file")
	if len(wrong) > 0 {
		return errors.New("fill in: " + strings.Join(wrong, ", "))
	}
	return nil
}

// DID is the did:web name of the domain.
func (c Config) DID() string { return "did:web:" + c.Domain }

// URL is where a published credential is found, which is also its id.
func (c Config) URL(file string) string { return "https://" + c.Domain + "/gaia-x/" + file }

func enc(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// Sign wraps a credential or presentation in an ES256 JWT, as Gaia-X reads them.
func (c Config) Sign(key *ecdsa.PrivateKey, kind string, payload any) (string, error) {
	head, err := json.Marshal(map[string]string{"alg": "ES256", "typ": kind + "+jwt", "cty": kind, "iss": c.DID(), "kid": c.DID() + "#key-0"})
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	signed := enc(head) + "." + enc(body)
	sum := sha256.Sum256([]byte(signed))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signed + "." + enc(sig), nil
}

// Verify checks a token made by Sign and returns its payload.
func Verify(token string, key *ecdsa.PublicKey) ([]byte, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("not a signed token")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) != 64 {
		return nil, errors.New("bad signature")
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(key, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		return nil, errors.New("the signature does not match")
	}
	return base64.RawURLEncoding.DecodeString(parts[1])
}

// DIDDocument publishes the public key and where its certificate chain is.
func (c Config) DIDDocument(key *ecdsa.PublicKey) ([]byte, error) {
	point, err := key.Bytes() // 0x04, X, Y
	if err != nil || len(point) != 65 {
		return nil, errors.New("the key is not a P-256 key")
	}
	id := c.DID() + "#key-0"
	return json.MarshalIndent(map[string]any{
		"@context": []string{"https://www.w3.org/ns/did/v1", "https://w3id.org/security/suites/jws-2020/v1"},
		"id":       c.DID(),
		"verificationMethod": []any{map[string]any{"id": id, "type": "JsonWebKey2020", "controller": c.DID(),
			"publicKeyJwk": map[string]string{"kty": "EC", "crv": "P-256", "alg": "ES256",
				"x": enc(point[1:33]), "y": enc(point[33:]), "x5u": "https://" + c.Domain + "/.well-known/x509CertificateChain.pem"}}},
		"assertionMethod": []string{id},
	}, "", "  ")
}

func (c Config) credential(file, kind string, now time.Time, subject map[string]any) map[string]any {
	subject["id"] = c.URL(file) + "#cs"
	return map[string]any{
		"@context": []any{credentialsContext, c.Context, map[string]string{"vcard": "http://www.w3.org/2006/vcard/ns#", "schema": "https://schema.org/"}},
		"type":     []string{"VerifiableCredential", kind}, "id": c.URL(file), "issuer": c.DID(),
		"validFrom": now.Format(time.RFC3339), "validUntil": now.AddDate(1, 0, 0).Format(time.RFC3339),
		"credentialSubject": subject,
	}
}

// The files the company signs. The registration number is signed by the notary.
const (
	LegalPersonFile  = "legal-person.jwt"
	TermsFile        = "terms-and-conditions.jwt"
	OfferingFile     = "service-offering.jwt"
	NumberFile       = "registration-number.jwt"
	PresentationFile = "presentation.jwt"
	ComplianceFile   = "compliance.jwt"
)

// Credentials builds what the company states about itself and its service.
// terms is the content of the service's terms document.
func (c Config) Credentials(terms []byte, now time.Time) map[string]map[string]any {
	address := func() map[string]string {
		return map[string]string{"type": "gx:Address", "gx:countryCode": c.Company.Country,
			"vcard:street-address": c.Company.Street, "vcard:locality": c.Company.City, "vcard:postal-code": c.Company.PostalCode}
	}
	sum := sha256.Sum256(terms)
	offering := map[string]any{
		"schema:name": c.Service.Name, "schema:description": c.Service.Description,
		"gx:providedBy": map[string]string{"id": c.URL(LegalPersonFile) + "#cs"},
		"gx:serviceOfferingTermsAndConditions": []any{map[string]string{"type": "gx:TermsAndConditions",
			"gx:url": c.Service.TermsURL, "gx:hash": hex.EncodeToString(sum[:])}},
		"gx:dataProtectionRegime": []string{"GDPR2016"},
	}
	maps.Copy(offering, c.Service.Extra)
	return map[string]map[string]any{
		LegalPersonFile: c.credential(LegalPersonFile, "gx:LegalPerson", now, map[string]any{
			"schema:name": c.Company.Name, "gx:registrationNumber": map[string]string{"id": c.URL(NumberFile) + "#cs"},
			"gx:headquartersAddress": address(), "gx:legalAddress": address()}),
		TermsFile:    c.credential(TermsFile, "gx:Issuer", now, map[string]any{"gaiaxTermsAndConditions": c.GaiaXTermsHash}),
		OfferingFile: c.credential(OfferingFile, "gx:ServiceOffering", now, offering),
	}
}

// Presentation signs the given credential tokens together for submission.
func (c Config) Presentation(key *ecdsa.PrivateKey, tokens []string) (string, error) {
	list := []any{}
	for _, t := range tokens {
		if strings.Count(t, ".") != 2 {
			return "", fmt.Errorf("not a signed credential: %.20q", t)
		}
		list = append(list, map[string]string{"@context": credentialsContext, "type": "EnvelopedVerifiableCredential", "id": "data:application/vc+jwt," + t})
	}
	return c.Sign(key, "vp", map[string]any{"@context": []string{credentialsContext}, "type": []string{"VerifiablePresentation"},
		"issuer": c.DID(), "verifiableCredential": list})
}
