package web

import (
	"os"
	"regexp"
	"testing"
)

// The page finds its parts by id, so a second one with the same id never works.
func TestIDsAreUnique(t *testing.T) {
	page, err := os.ReadFile("static/index.html")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`\sid="([^"]+)"`).FindAllSubmatch(page, -1) {
		if id := string(m[1]); seen[id] {
			t.Errorf("two parts have the id %q", id)
		} else {
			seen[id] = true
		}
	}
	if len(seen) < 100 {
		t.Fatal("found only ", len(seen), " ids")
	}
}
