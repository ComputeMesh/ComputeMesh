package agent

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestListening(t *testing.T) {
	v4, v6 := filepath.Join(t.TempDir(), "tcp"), filepath.Join(t.TempDir(), "tcp6")
	// Port 22 for everyone, 8080 on the machine only, and a connection on 443.
	if err := os.WriteFile(v4, []byte("  sl  local_address rem_address   st\n   0: 00000000:0016 00000000:0000 0A 0\n   1: 0100007F:1F90 00000000:0000 0A 0\n   2: 0A00000A:01BB 0B00000A:C350 01 0\nbroken\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Port 22 again, 3000 for everyone, 5000 on ::1, 6000 on ::ffff:127.0.0.1.
	if err := os.WriteFile(v6, []byte("   0: 00000000000000000000000000000000:0016 0:0 0A\n   1: 00000000000000000000000000000000:0BB8 0:0 0A\n   2: 00000000000000000000000001000000:1388 0:0 0A\n   3: 0000000000000000FFFF00000100007F:1770 0:0 0A\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := listening(v4, v6, "/does/not/exist"); !slices.Equal(got, []int{22, 3000}) {
		t.Fatal(got)
	}
}

func TestOutgoing(t *testing.T) {
	refuses := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer refuses.Close()
	strange := httptest.NewTLSServer(http.NotFoundHandler())
	defer strange.Close()
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	a := &Agent{Places: []Place{{"a", refuses.URL}, {"b", gone.URL}, {"c", strange.URL}, {"d", "http://no-such-place.invalid/"}}}
	for i, o := range a.outgoing(t.Context()) {
		if want := []string{"", "refused", "tls", "dns"}[i]; o.Error != want || o.Host == "" {
			t.Errorf("%s: %+v, want %q", o.Name, o, want)
		}
	}
}
