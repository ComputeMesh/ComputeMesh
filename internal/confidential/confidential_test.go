package confidential

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSeal(t *testing.T) {
	secret, other := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	open := func(sealed, secret []byte, kind string) ([]byte, error) {
		r, err := Open(bytes.NewReader(sealed), secret, kind)
		if err != nil {
			return nil, err
		}
		return io.ReadAll(r)
	}
	for _, size := range []int{0, 1, chunkSize - 1, chunkSize, chunkSize + 1, 3 * chunkSize} {
		plain := make([]byte, size)
		_, _ = rand.Read(plain)
		var out bytes.Buffer
		if err := Seal(&out, bytes.NewReader(plain), secret, JobStream); err != nil {
			t.Fatal(err)
		}
		sealed := out.Bytes()
		if got, err := open(sealed, secret, JobStream); err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("%d bytes did not come back: %v", size, err)
		}
		head := len(sealMagic) + saltSize
		changed := bytes.Clone(sealed)
		changed[len(changed)-1] ^= 1
		bad := map[string][]byte{"changed": changed, "longer": append(bytes.Clone(sealed), 0), "no data": sealed[:head], "cut": sealed[:len(sealed)-1]}
		if size > chunkSize {
			bad["cut between chunks"] = sealed[:head+chunkSize+16]
		}
		if size == 3*chunkSize {
			a, b := sealed[head:head+chunkSize+16], sealed[head+chunkSize+16:head+2*(chunkSize+16)]
			bad["reordered"] = bytes.Join([][]byte{sealed[:head], b, a, sealed[head+2*(chunkSize+16):]}, nil)
		}
		for name, b := range bad {
			if _, err := open(b, secret, JobStream); !errors.Is(err, ErrSealed) {
				t.Errorf("%d bytes, %s: %v", size, name, err)
			}
		}
		if _, err := open(sealed, other, JobStream); !errors.Is(err, ErrSealed) {
			t.Errorf("another key opened it: %v", err)
		}
		if _, err := open(sealed, secret, ResultStream); !errors.Is(err, ErrSealed) {
			t.Errorf("a job passed as a result: %v", err)
		}
	}
}

func TestWrap(t *testing.T) {
	a, err := NewGuestKey()
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewGuestKey()
	if err != nil {
		t.Fatal(err)
	}
	secret := bytes.Repeat([]byte{7}, 32)
	wrapped, err := Wrap(a.Public(), secret)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := a.Unwrap(wrapped); err != nil || !bytes.Equal(got, secret) {
		t.Fatalf("the key did not arrive: %v", err)
	}
	if _, err := b.Unwrap(wrapped); err == nil {
		t.Fatal("another virtual machine opened the key")
	}
	if bytes.Contains(wrapped, secret) {
		t.Fatal("the key is readable")
	}
}

type entry struct {
	name, body, link string
	kind             byte
}

func layer(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	w := tar.NewWriter(z)
	for _, e := range entries {
		if e.kind == 0 {
			e.kind = tar.TypeReg
		}
		if err := w.WriteHeader(&tar.Header{Name: e.name, Linkname: e.link, Mode: 0o755, Size: int64(len(e.body)), Typeflag: e.kind}); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, e.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(w.Close(), z.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestImage(t *testing.T) {
	blobs := map[string][]byte{}
	put := func(b []byte) map[string]any {
		sum := sha256.Sum256(b)
		d := "sha256:" + hex.EncodeToString(sum[:])
		blobs[d] = b
		return map[string]any{"digest": d, "size": len(b), "mediaType": "application/vnd.oci.image.layer.v1.tar+gzip"}
	}
	jsonOf := func(v any) []byte { b, _ := json.Marshal(v); return b }
	outside := filepath.Join(t.TempDir(), "outside")
	one := layer(t, entry{name: "dir/", kind: tar.TypeDir}, entry{name: "dir/old", body: "old"}, entry{name: "dir/keep", body: "keep"},
		entry{name: "full/a", body: "a"}, entry{name: "tool", body: "tool"}, entry{name: "hard", link: "tool", kind: tar.TypeLink})
	two := layer(t, entry{name: "dir/.wh.old"}, entry{name: "full/.wh..wh..opq"}, entry{name: "full/b", body: "b"},
		entry{name: "tool", body: "newer"}, entry{name: "../../escape", body: "x"}, entry{name: "away", link: outside, kind: tar.TypeSymlink})
	config := put(jsonOf(map[string]any{"config": map[string]any{"Cmd": []string{"tool"}, "WorkingDir": "/dir"}}))
	m := put(jsonOf(map[string]any{"config": config, "layers": []any{put(one), put(two)}}))
	m["platform"] = map[string]string{"os": "linux", "architecture": "amd64"}
	index := put(jsonOf(map[string]any{"manifests": []any{m}}))["digest"].(string)

	var web *httptest.Server
	web = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_, _ = io.WriteString(w, `{"token":"t"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer t" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+web.URL+`/token",service="s"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write(blobs[r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]])
	}))
	defer web.Close()
	get := func() ([]byte, error) {
		var out bytes.Buffer
		_, err := fetch(context.Background(), &registryClient{http: web.Client(), base: web.URL, repo: "r"}, index, &out)
		return out.Bytes(), err
	}
	archive, err := get()
	if err != nil {
		t.Fatal(err)
	}
	unpack := func(archive []byte, digest string) (string, ImageConfig, error) {
		dir := t.TempDir()
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		c, err := Unpack(bytes.NewReader(archive), digest, root)
		return dir, c, err
	}
	dir, c, err := unpack(archive, index)
	if err != nil {
		t.Fatal(err)
	}
	if c.Config.WorkingDir != "/dir" || len(c.Config.Cmd) != 1 {
		t.Fatalf("configuration: %+v", c)
	}
	for name, want := range map[string]string{"dir/keep": "keep", "full/b": "b", "tool": "newer", "hard": "tool", "escape": "x", "dir/old": "", "full/a": ""} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if want == "" && !errors.Is(err, os.ErrNotExist) || want != "" && string(got) != want {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	// The machine's owner changes one byte anywhere: the image is refused.
	for at := 0; at < len(archive); at += 97 {
		bad := bytes.Clone(archive)
		bad[at] ^= 1
		dir, _, err := unpack(bad, index)
		if err != nil {
			continue
		}
		// Only padding and unused header fields may differ.
		if got, _ := os.ReadFile(filepath.Join(dir, "tool")); string(got) != "newer" {
			t.Fatalf("a change at byte %d was not noticed", at)
		}
	}
	if _, _, err := unpack(archive, "sha256:"+strings.Repeat("0", 64)); err == nil {
		t.Fatal("another image was accepted")
	}
	// A layer cannot write through a link that leaves the image.
	evil := layer(t, entry{name: "away", link: outside, kind: tar.TypeSymlink}, entry{name: "away/x", body: "x"})
	evilManifest := put(jsonOf(map[string]any{"config": config, "layers": []any{put(evil)}}))
	index = evilManifest["digest"].(string)
	if archive, err = get(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := unpack(archive, index); err == nil {
		t.Fatal("a layer wrote outside the image")
	}
	// A registry that answers with something else is refused at once.
	blobs[index] = []byte("{}")
	if _, err := get(); err == nil {
		t.Fatal("a wrong manifest was accepted")
	}
}

func TestParseImage(t *testing.T) {
	d := "@sha256:" + strings.Repeat("a", 64)
	for in, want := range map[string]string{"busybox:1.37" + d: "registry-1.docker.io library/busybox", "a/b" + d: "registry-1.docker.io a/b",
		"ghcr.io/a/b:v1" + d: "ghcr.io a/b", "host:5000/x" + d: "host:5000 x", "docker.io/library/x" + d: "registry-1.docker.io library/x"} {
		if r, repo, _, err := ParseImage(in); err != nil || r+" "+repo != want {
			t.Errorf("%s: %s %s %v", in, r, repo, err)
		}
	}
	for _, in := range []string{"busybox", "busybox:latest", "x@sha256:abc"} {
		if _, _, _, err := ParseImage(in); err == nil {
			t.Errorf("%s was accepted", in)
		}
	}
}
