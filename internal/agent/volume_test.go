package agent

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func TestVolume(t *testing.T) {
	from, to, archive := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "v.tar.gz")
	os.MkdirAll(filepath.Join(from, "sub"), 0o755)
	os.WriteFile(filepath.Join(from, "sub", "f"), []byte("kept"), 0o644)
	os.Symlink("/etc/passwd", filepath.Join(from, "link"))
	if err := packVolume(from, archive, 100); err != nil {
		t.Fatal(err)
	}
	if err := unpackVolume(archive, to, 100); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(to, "sub", "f")); err != nil || string(b) != "kept" {
		t.Fatal(string(b), err)
	}
	if _, err := os.Lstat(filepath.Join(to, "link")); err == nil {
		t.Fatal("a link was kept")
	}
	if err := unpackVolume(archive, t.TempDir(), 3); err == nil {
		t.Fatal("too large was accepted")
	}
	if err := packVolume(from, archive, 3); err == nil {
		t.Fatal("too large was packed")
	}

	// An archive the customer made themselves cannot write outside the volume.
	f, _ := os.Create(archive)
	z := gzip.NewWriter(f)
	w := tar.NewWriter(z)
	w.WriteHeader(&tar.Header{Name: "../escaped", Size: 1, Typeflag: tar.TypeReg, Mode: 0o644})
	w.Write([]byte("x"))
	w.Close()
	z.Close()
	f.Close()
	if err := unpackVolume(archive, to, 100); err == nil {
		t.Fatal("escaped")
	}
}
