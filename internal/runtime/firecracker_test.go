package runtime

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The disk a microVM writes is untrusted: a job may have put anything on it.
func TestReadOutputTrustsNothing(t *testing.T) {
	disk := func(files ...[2]string) *bytes.Reader {
		var b bytes.Buffer
		w := tar.NewWriter(&b)
		for _, f := range files {
			if err := w.WriteHeader(&tar.Header{Name: f[0], Size: int64(len(f[1])), Typeflag: tar.TypeReg, Mode: 0o600}); err != nil {
				t.Fatal(err)
			}
			w.Write([]byte(f[1]))
		}
		w.Close()
		return bytes.NewReader(b.Bytes())
	}
	dir := t.TempDir()
	logs, status, err := readOutput(disk([2]string{"log", "hello"}, [2]string{"status.json", `{"exit":0}`}, [2]string{"result", "42"}), dir, 10)
	if got, _ := os.ReadFile(filepath.Join(dir, "result")); err != nil || logs != "hello" || status == nil || status.Exit != 0 || string(got) != "42" {
		t.Fatal(logs, status, err)
	}
	for name, bad := range map[string]*bytes.Reader{
		"another name":   disk([2]string{"../../escape", "x"}),
		"too large":      disk([2]string{"result", "0123456789a"}),
		"not an archive": bytes.NewReader(bytes.Repeat([]byte("junk"), 512)),
	} {
		out := t.TempDir()
		if _, _, err := readOutput(bad, out, 10); err == nil {
			t.Error(name, ": accepted")
		}
		if left, _ := os.ReadDir(out); len(left) != 0 {
			t.Error(name, ": wrote ", left)
		}
	}
	link := &bytes.Buffer{}
	w := tar.NewWriter(link)
	w.WriteHeader(&tar.Header{Name: "result", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
	w.Close()
	if _, _, err := readOutput(bytes.NewReader(link.Bytes()), t.TempDir(), 10); err == nil {
		t.Error("a link was accepted")
	}
}
