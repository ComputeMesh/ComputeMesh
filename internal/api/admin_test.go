package api

import (
	"net/http/httptest"
	"net/netip"
	"testing"
)

// The operator's fixed key works only from the addresses named for it.
func TestAdminFrom(t *testing.T) {
	s := &Server{ClientIPHeader: "X-Real-IP"}
	from := func(ip string) bool {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("X-Real-IP", ip)
		return s.adminFrom(r)
	}
	if !from("203.0.113.9") {
		t.Fatal("no list means any address")
	}
	s.AdminIPs = []netip.Prefix{netip.MustParsePrefix("203.0.113.7/32")}
	for ip, want := range map[string]bool{"203.0.113.7": true, "::ffff:203.0.113.7": true, "127.0.0.1": true, "203.0.113.9": false, "junk": false} {
		if from(ip) != want {
			t.Errorf("%s: %v", ip, !want)
		}
	}
}
