package api

import (
	"strings"
	"testing"
)

func TestTagList(t *testing.T) {
	long := strings.Repeat("ü", 40)
	for text, want := range map[string]string{
		"": "", " , ": "", "training": "training", " a ,b,, A": "a, b", "1,2,3,4,5": "1, 2, 3, 4, 5", long: long,
		"1,2,3,4,5,6": "bad", long + "x": "bad", "a\nb": "bad",
	} {
		got, ok := tagList(text)
		if !ok {
			got = "bad"
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}
