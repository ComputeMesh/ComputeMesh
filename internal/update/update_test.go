package update

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestOnlyNewerSignedBuildsAreInstalled(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	_, other, _ := ed25519.GenerateKey(nil)
	binary := []byte("new agent")
	var manifest Manifest
	served := binary
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/downloads/agent-x.json" {
			_ = json.NewEncoder(w).Encode(manifest)
			return
		}
		_, _ = w.Write(served)
	}))
	defer s.Close()
	path := filepath.Join(t.TempDir(), "agent")
	apply := func() (bool, error) {
		return Apply(context.Background(), s.Client(), s.URL, "agent-x", base64.StdEncoding.EncodeToString(public), 10, path)
	}
	for name, c := range map[string]struct {
		m    Manifest
		body []byte
	}{
		"wrong key":      {Sign(other, "agent-x", 11, binary), binary},
		"other platform": {Sign(private, "agent-y", 11, binary), binary},
		"changed file":   {Sign(private, "agent-x", 11, binary), []byte("evil")},
		"older":          {Sign(private, "agent-x", 9, binary), binary},
	} {
		manifest, served = c.m, c.body
		if ok, _ := apply(); ok {
			t.Fatal("installed: ", name)
		}
	}
	manifest, served = Sign(private, "agent-x", 11, binary), binary
	if ok, err := apply(); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if got, _ := os.ReadFile(path); string(got) != "new agent" {
		t.Fatalf("%q", got)
	}
}
