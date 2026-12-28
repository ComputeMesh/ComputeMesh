package main

import (
	"bytes"
	"testing"
)

func TestSplitKeepsOrderAndHeader(t *testing.T) {
	parts := split([]byte("h\n1\n2\n3\n4\n5"), 2, true)
	if got := string(bytes.Join(parts, []byte("|"))); got != "h\n1\n2\n3\n|h\n4\n5" {
		t.Fatalf("%q", got)
	}
}
