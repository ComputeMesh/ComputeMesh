package test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The landing page and the documentation's home page say the same things.
func TestLandingPageMatchesTheDocs(t *testing.T) {
	read := func(path string) string {
		b, err := os.ReadFile(path)
		must(t, err)
		return string(b)
	}
	page, docs := read("../internal/web/static/index.html"), read("../docs-site/index.md")
	page = page[strings.Index(page, `<div id="login"`):strings.Index(page, `<div id="app"`)]
	// Compare words only, without each format's markup.
	plain := func(s string) string {
		s = regexp.MustCompile(`<[^>]+>|\*\*|"|(?m)^\s*(- title:|details:|text:|tagline:|\d\.)`).ReplaceAllString(s, " ")
		return strings.Join(strings.Fields(s), " ")
	}
	words := plain(docs)
	var said []string
	for _, pattern := range []string{`<h1>(.*?)</h1>`, `<h1>.*?</h1>\s*<p>(.*?)</p>`, `<h3>(.*?)</h3>`, `</h3><p>(.*?)</p>`,
		`<li>(.*?)</li>`, `<p class="note">(.*?)</p>`} {
		found := regexp.MustCompile(pattern).FindAllStringSubmatch(page, -1)
		if len(found) == 0 {
			t.Fatal("nothing matches ", pattern)
		}
		for _, m := range found {
			said = append(said, plain(m[1]))
		}
	}
	for _, text := range said {
		if !strings.Contains(words, text) {
			t.Errorf("the documentation does not say: %s", text)
		}
	}
}
