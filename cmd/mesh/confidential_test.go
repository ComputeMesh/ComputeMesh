package main

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"computemesh/internal/confidential"
)

func TestSealJob(t *testing.T) {
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in"), filepath.Join(dir, "job.sealed")
	if err := os.WriteFile(in, []byte("private data"), 0o600); err != nil {
		t.Fatal(err)
	}
	image := "busybox@sha256:" + strings.Repeat("a", 64)
	args := []string{"-image", image, "-input", in, "-env", "A=1", "-cpu", "2", "-o", out, "--", "sh", "-c", "private command"}
	if err := sealJob(args); err != nil {
		t.Fatal(err)
	}
	sealed, err := os.ReadFile(out)
	if err != nil || bytes.Contains(sealed, []byte("private")) || bytes.Contains(sealed, []byte("busybox")) {
		t.Fatalf("not sealed: %v", err)
	}
	if st, err := os.Stat(out + ".key"); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("others can read the key: %v", err)
	}
	key, err := readKey(out + ".key")
	if err != nil || key.CPU != 2 || key.Image != image {
		t.Fatalf("%+v %v", key, err)
	}
	opened, err := confidential.Open(bytes.NewReader(sealed), key.Secret, confidential.JobStream)
	if err != nil {
		t.Fatal(err)
	}
	r := tar.NewReader(opened)
	var job confidential.Job
	if h, err := r.Next(); err != nil || h.Name != "job.json" || json.NewDecoder(r).Decode(&job) != nil || len(job.Command) != 3 || job.Env[0] != "A=1" {
		t.Fatalf("job: %+v %v", job, err)
	}
	if h, err := r.Next(); err != nil || h.Name != "input" {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(r); string(b) != "private data" {
		t.Fatalf("input: %q", b)
	}
	// A second job never replaces the first one's key.
	if err := sealJob(args); !errors.Is(err, os.ErrExist) {
		t.Fatalf("overwritten: %v", err)
	}
	if again, err := readKey(out + ".key"); err != nil || !bytes.Equal(again.Secret, key.Secret) {
		t.Fatal("the key was lost")
	}
}

func TestReleaseOnlyAfterTheCheck(t *testing.T) {
	guest, err := confidential.NewGuestKey()
	if err != nil {
		t.Fatal(err)
	}
	evidence, _ := json.Marshal(confidential.Evidence{Key: guest.Public()})
	secret := bytes.Repeat([]byte{3}, 32)
	var given []byte
	var calls []string
	state := "assigned"
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch {
		case r.URL.Path == "/v1/jobs/7":
			_ = json.NewEncoder(w).Encode(map[string]string{"state": state, "output_url": "/blobs/x"})
		case strings.HasSuffix(r.URL.Path, "/evidence"):
			_ = json.NewEncoder(w).Encode(map[string]any{"lease": 4, "evidence": evidence})
		case strings.HasSuffix(r.URL.Path, "/key"):
			var m struct {
				Lease int64
				Key   []byte
			}
			_ = json.NewDecoder(r.Body).Decode(&m)
			if m.Lease == 4 {
				given, state = m.Key, "succeeded"
			}
		}
	}))
	defer web.Close()
	defer func(old string) { server = old }(server)
	server = web.URL

	_, err = waitSealed("/v1/jobs/7", func(confidential.Evidence) ([]byte, error) { return nil, errors.New("not genuine") })
	if err == nil || !strings.Contains(err.Error(), "not genuine") || given != nil || calls[len(calls)-1] != "POST /v1/jobs/7/cancel" {
		t.Fatalf("a machine that failed the check: %v %v", err, calls)
	}
	url, err := waitSealed("/v1/jobs/7", func(e confidential.Evidence) ([]byte, error) { return confidential.Wrap(e.Key, secret) })
	if err != nil || url != web.URL+"/blobs/x" {
		t.Fatalf("%q %v", url, err)
	}
	if got, err := guest.Unwrap(given); err != nil || !bytes.Equal(got, secret) {
		t.Fatalf("the key did not arrive: %v", err)
	}
}

func TestOpenResult(t *testing.T) {
	secret := make([]byte, 32)
	result := func(status string) []byte {
		var plain, sealed bytes.Buffer
		w := tar.NewWriter(&plain)
		for _, f := range [][2]string{{"log", "said"}, {"status.json", status}, {"result", "answer"}} {
			_ = w.WriteHeader(&tar.Header{Name: f[0], Size: int64(len(f[1])), Typeflag: tar.TypeReg})
			_, _ = io.WriteString(w, f[1])
		}
		w.Close()
		if err := confidential.Seal(&sealed, &plain, secret, confidential.ResultStream); err != nil {
			t.Fatal(err)
		}
		return sealed.Bytes()
	}
	var out, logs bytes.Buffer
	good := result(`{"exit":0}`)
	if err := openResult(bytes.NewReader(good), secret, &out, &logs); err != nil || out.String() != "answer" || logs.String() != "said" {
		t.Fatalf("%v %q %q", err, out.String(), logs.String())
	}
	if err := openResult(bytes.NewReader(good[:len(good)-1]), secret, io.Discard, io.Discard); !errors.Is(err, confidential.ErrSealed) {
		t.Fatalf("a cut result was accepted: %v", err)
	}
	for _, bad := range []string{`{"exit":2}`, `{"exit":-1,"error":"x"}`, `{}`} {
		err := openResult(bytes.NewReader(result(bad)), secret, io.Discard, io.Discard)
		if err == nil {
			t.Errorf("%s: %v", bad, err)
		}
	}
}
