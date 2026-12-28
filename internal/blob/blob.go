// Package blob is a local stand-in for S3: files reached through short-lived signed URLs.
package blob

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

const MaxSize = 100 << 20

var validKey = regexp.MustCompile(`^[a-z0-9-]+$`)

type Store struct {
	Dir    string
	secret []byte
}

func New(dir string) (*Store, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	return &Store{Dir: dir, secret: secret}, os.MkdirAll(dir, 0o700)
}

func (s *Store) sign(method, key string, exp int64) string {
	m := hmac.New(sha256.New, s.secret)
	fmt.Fprintf(m, "%s\n%s\n%d", method, key, exp)
	return hex.EncodeToString(m.Sum(nil))
}

// URL returns a relative URL allowing one method on one key until ttl passes.
func (s *Store) URL(method, key string, ttl time.Duration) string {
	exp := time.Now().Add(ttl).Unix()
	return fmt.Sprintf("/blobs/%s?exp=%d&sig=%s", key, exp, s.sign(method, key, exp))
}

func (s *Store) Put(key string, r io.Reader) error {
	if !validKey.MatchString(key) {
		return fmt.Errorf("bad key")
	}
	f, err := os.CreateTemp(s.Dir, ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = io.Copy(f, r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(s.Dir, key))
}

func (s *Store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	exp, _ := strconv.ParseInt(r.URL.Query().Get("exp"), 10, 64)
	want := s.sign(r.Method, key, exp)
	if !validKey.MatchString(key) || time.Now().Unix() > exp || !hmac.Equal([]byte(want), []byte(r.URL.Query().Get("sig"))) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodPut {
		if err := s.Put(key, http.MaxBytesReader(w, r.Body, MaxSize)); err != nil {
			http.Error(w, "upload failed", http.StatusBadRequest)
		}
		return
	}
	http.ServeFile(w, r, filepath.Join(s.Dir, key))
}
