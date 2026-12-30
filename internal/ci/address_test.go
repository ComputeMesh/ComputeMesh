package ci

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestAddress(t *testing.T) {
	if got, err := Address(" https://GitLab.example.com/ "); err != nil || got != "https://gitlab.example.com" {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"http://gitlab.example.com", "https://u:p@host", "https://host/path", "https://host?x=1", "gitlab.example.com", ""} {
		if _, err := Address(bad); err == nil {
			t.Fatal("accepted ", bad)
		}
	}
	local := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer local.Close()
	if _, err := Client(local.URL, nil).Get(local.URL); err == nil {
		t.Fatal("a private address was called")
	}
	res, err := Client(local.URL, []string{"127.0.0.1"}).Get(local.URL)
	if err != nil {
		t.Fatal("an allowed host was refused: ", err)
	}
	res.Body.Close()
}

func TestPublic(t *testing.T) {
	for address, want := range map[string]bool{"9.9.9.9": true, "2620:fe::fe": true, "127.0.0.1": false, "10.0.0.1": false, "172.16.0.1": false, "192.168.1.1": false,
		"169.254.169.254": false, "100.64.0.1": false, "0.0.0.0": false, "::": false, "::1": false, "fe80::1": false, "fd00::1": false, "::ffff:10.0.0.1": false,
		"::a00:1": false, "64:ff9b::a9fe:a9fe": false, "64:ff9b::a00:1": false, "2002:a00:1::": false, "240.0.0.1": false, "198.18.0.1": false, "224.0.0.1": false} {
		if Public(netip.MustParseAddr(address)) != want {
			t.Error(address, " is not judged ", want)
		}
	}
}
