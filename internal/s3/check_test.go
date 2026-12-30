package s3

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A bucket that keeps files in memory and refuses the methods in deny.
func fake(files map[string]string, deny string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/bucket"), "/")
		if strings.Contains(deny, r.Method) && key != "" {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, "<Error><Code>AccessDenied</Code></Error>")
			return
		}
		switch {
		case key == "":
			fmt.Fprint(w, "<ListBucketResult>")
			for k := range files {
				if strings.HasPrefix(k, r.URL.Query().Get("prefix")) {
					fmt.Fprintf(w, "<Contents><Key>%s</Key><Size>1</Size></Contents>", k)
				}
			}
			fmt.Fprint(w, "</ListBucketResult>")
		case r.Method == "PUT":
			data, _ := io.ReadAll(r.Body)
			files[key] = string(data)
		case r.Method == "DELETE":
			delete(files, key)
			w.WriteHeader(http.StatusNoContent)
		default:
			fmt.Fprint(w, files[key])
		}
	}))
}

func TestCheck(t *testing.T) {
	all := Checks{Folder: "in/", List: true, Read: true, Write: true, Delete: true}
	for _, c := range []struct {
		name, deny, want string
		checks           Checks
		left             int // files in the bucket afterwards
	}{
		{"all", "", "list+ write+ read+ delete+", all, 1},
		{"no delete", "DELETE", "list+ write+ read+ delete-", all, 2},
		{"read only key", "PUT DELETE", "list+ write- read- delete-", all, 1},
		{"read an own file", "PUT DELETE", "read+", Checks{Read: true}, 1},
		{"empty folder", "", "read-", Checks{Read: true, Folder: "none/"}, 1},
		{"delete alone touches nothing", "", "delete-", Checks{Delete: true}, 1},
	} {
		files := map[string]string{"in/own.csv": "x"}
		srv := fake(files, c.deny)
		b := Bucket{Endpoint: srv.URL, Region: "x", Name: "bucket", Key: "k", Secret: "s"}
		var got []string
		for _, r := range b.Check(context.Background(), srv.Client(), c.checks, "test.txt") {
			got = append(got, r.Check+map[bool]string{true: "+", false: "-"}[r.OK])
			if strings.Contains(r.Text, "X-Amz") {
				t.Error("a signed link is shown:", r.Text)
			}
		}
		srv.Close()
		if strings.Join(got, " ") != c.want || len(files) != c.left || files["in/own.csv"] != "x" {
			t.Errorf("%s: %v, files %v", c.name, got, files)
		}
	}
}

func TestAzure(t *testing.T) {
	b := Bucket{Endpoint: "https://acct.blob.core.windows.net", Name: "data", Key: "acct", Secret: "c2VjcmV0"}
	link := b.Link("PUT", "a b/c.txt", 0)
	if !b.Azure() || !strings.HasPrefix(link, "https://acct.blob.core.windows.net/data/a%20b/c.txt?") || strings.Contains(link, "X-Amz") {
		t.Fatal(link)
	}
	if k, _ := UploadHeader(link); k != "x-ms-blob-type" {
		t.Fatal("Azure refuses an upload without its type")
	}
	if k, _ := UploadHeader((Bucket{Region: "eu", Name: "b"}).Link("PUT", "x", 0)); k != "" {
		t.Fatal("other storage got Azure's header")
	}
}
