package ci

import (
	"net/http"
	"net/http/httptest"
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
