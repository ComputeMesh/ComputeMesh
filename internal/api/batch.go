package api

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"computemesh/internal/store"
)

const (
	maxParts = 50
	maxURL   = 4096
)

// storageLink accepts only a signed https link without a password in it.
func storageLink(s string) bool {
	if s == "" {
		return true
	}
	u, err := url.Parse(s)
	return err == nil && len(s) <= maxURL && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

// headerTypes are job types whose first line every part needs.
var headerTypes = map[string]bool{"classify": true, "csv-to-jsonl": true}

// lineTypes can be split because each line is handled on its own.
var lineTypes = map[string]bool{"": true, "embeddings": true, "evaluate": true, "classify": true, "csv-to-jsonl": true}

// split cuts the lines of input into at most n parts of nearly equal size.
func split(input []byte, n int, header bool) ([][]byte, error) {
	var lines [][]byte
	for _, l := range bytes.SplitAfter(input, []byte("\n")) {
		if len(bytes.TrimSpace(l)) > 0 {
			if l[len(l)-1] != '\n' {
				l = append(slices.Clone(l), '\n')
			}
			lines = append(lines, l)
		}
	}
	var first []byte
	if header && len(lines) > 0 {
		first, lines = lines[0], lines[1:]
	}
	n = min(n, len(lines))
	if n < 2 {
		return nil, errors.New("splitting needs at least two lines of work in the input file")
	}
	parts := make([][]byte, n)
	for i := range parts {
		parts[i] = slices.Concat(append([][]byte{first}, lines[i*len(lines)/n:(i+1)*len(lines)/n]...)...)
	}
	return parts, nil
}

// batchResult joins the results of all parts, in order.
func (s *Server) batchResult(w http.ResponseWriter, r *http.Request) {
	parts, err := s.Sched.Batch(r.Context(), pathID(r))
	if err != nil {
		fail(w, err)
		return
	}
	if len(parts) == 0 || slices.ContainsFunc(parts, func(p store.Part) bool { return p.State != "succeeded" }) {
		http.Error(w, "not every part has finished successfully yet", http.StatusConflict)
		return
	}
	if slices.ContainsFunc(parts, func(p store.Part) bool { return p.OutputKey == "" }) {
		http.Error(w, "the results are in your own storage", http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="batch-`+strconv.FormatInt(pathID(r), 10)+`-result"`)
	for _, p := range parts {
		f, err := os.Open(filepath.Join(s.Blobs.Dir, p.OutputKey))
		if err != nil {
			return
		}
		_, err = io.Copy(w, f)
		f.Close()
		if err != nil {
			return
		}
	}
}

// Check is how the second run of a job compares with the first.
type Check struct {
	ID      int64  `json:"id"`
	State   string `json:"state"`
	Verdict string `json:"verdict"` // "", "match" or "different"
}

func (s *Server) digest(key string) ([]byte, error) {
	f, err := os.Open(filepath.Join(s.Blobs.Dir, key))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return h.Sum(nil), err
}

// check compares a job with its second run, or returns nil when it has none.
func (s *Server) check(r *http.Request, j store.Job) *Check {
	other, err := s.Sched.CheckOf(r.Context(), j.ID)
	if err != nil {
		return nil
	}
	c := &Check{ID: other.ID, State: other.State}
	if j.State == "succeeded" && other.State == "succeeded" {
		a, errA := s.digest(j.OutputKey)
		b, errB := s.digest(other.OutputKey)
		if errA == nil && errB == nil {
			c.Verdict = "different"
			if strings.Compare(string(a), string(b)) == 0 {
				c.Verdict = "match"
			}
		}
	}
	return c
}
