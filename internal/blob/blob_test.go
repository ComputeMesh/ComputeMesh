package blob

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A result that is a web page is saved, never shown: it would run on the
// dashboard's own address.
func TestNeverRendered(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put("out-1", strings.NewReader("<html><script>alert(1)</script></html>")); err != nil {
		t.Fatal(err)
	}
	m := http.NewServeMux()
	m.Handle("GET /blobs/{key}", s)
	get := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		m.ServeHTTP(w, httptest.NewRequest("GET", s.URL("GET", "out-1", time.Minute), nil))
		return w
	}
	w := get()
	h := w.Header()
	if w.Code != 200 || h.Get("Content-Type") != "application/octet-stream" || h.Get("Content-Disposition") != "attachment" ||
		h.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Fatal(w.Code, h)
	}
	if err := s.Delete("out-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("out-1"); err != nil {
		t.Fatal("deleting twice: ", err)
	}
	if s.Delete("../x") == nil {
		t.Fatal("deleted outside the folder")
	}
	if w := get(); w.Code != 404 {
		t.Fatal("still there: ", w.Code)
	}
}
