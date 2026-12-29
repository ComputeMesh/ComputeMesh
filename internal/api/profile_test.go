package api

import (
	"testing"

	"computemesh/internal/store"
)

func TestCheckProfile(t *testing.T) {
	p := store.Profile{Website: " example.com/about ", Contact: "contact@example.com"}
	if msg := checkProfile(&p); msg != "" || p.Website != "https://example.com/about" {
		t.Fatal(msg, p.Website)
	}
	for _, bad := range []store.Profile{
		{Website: "javascript:alert(1)"}, {Website: "http://example.com"}, {Website: "https://user@example.com"},
		{Website: "https://localhost"}, {Contact: "Someone <a@example.com>"}, {Contact: "a@example.com?bcc=b@example.com"},
	} {
		if checkProfile(&bad) == "" {
			t.Error("accepted ", bad)
		}
	}
}
