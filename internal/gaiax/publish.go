package gaiax

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"slices"
)

// Published lists the only files a server hands out, by address.
func Published() map[string]string {
	m := map[string]string{"/.well-known/did.json": "did.json", "/.well-known/x509CertificateChain.pem": "x509CertificateChain.pem"}
	for _, f := range []string{LegalPersonFile, TermsFile, OfferingFile, NumberFile, ComplianceFile} {
		m["/gaia-x/"+f] = f
	}
	return m
}

var types = map[string]string{".json": "application/did+json", ".pem": "application/x-pem-file", ".jwt": "application/vc+jwt"}

// Publish serves those files from dir, read only and to anyone. Anything that
// looks like a private key is refused, in case one was copied there by mistake.
func Publish(dir string) http.Handler {
	files := Published()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, ok := files[r.URL.Path]
		if !ok || !slices.Contains([]string{http.MethodGet, http.MethodHead}, r.Method) {
			http.NotFound(w, r)
			return
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || bytes.Contains(data, []byte("PRIVATE KEY")) || bytes.Contains(data, []byte(keyType)) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", types[filepath.Ext(name)])
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "max-age=300")
		_, _ = w.Write(data)
	})
}
