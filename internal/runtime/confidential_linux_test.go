package runtime

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"computemesh/internal/confidential"
	"computemesh/internal/confidential/verify"
)

// TestConfidentialGuest boots the real guest. guest/test.sh runs it without memory
// encryption, which needs QEMU but no special processor. guest/hardware-test.sh
// sets MESH_GUEST_SNP and runs it on an AMD EPYC server, where this test is also
// the customer who checks the machine, and the owner who tries to get in.
func TestConfidentialGuest(t *testing.T) {
	dir := os.Getenv("MESH_GUEST_DIR")
	if dir == "" {
		t.Skip("set MESH_GUEST_DIR to the built guest")
	}
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Minute)
	defer stop()
	snp := os.Getenv("MESH_GUEST_SNP") == "1"
	c := Confidential{Dir: dir, plain: !snp}
	known, err := confidential.Published()
	if err != nil {
		t.Fatal(err)
	}
	if snp {
		if err := c.Prepare(ctx); err != nil {
			t.Fatal(err)
		}
	}
	cpus := 2
	secret := bytes.Repeat([]byte{5}, 32)
	marker := "very-secret-input-" + strings.ToLower(rand.Text())

	run := func(t *testing.T, name string, job confidential.Job, image string, unlock func(confidential.Evidence) ([]byte, error)) (string, map[string]string, error) {
		in, out := t.TempDir(), t.TempDir()
		var plain, sealed bytes.Buffer
		w := tar.NewWriter(&plain)
		spec, _ := json.Marshal(job)
		for _, f := range []struct{ name, body string }{{"job.json", string(spec)}, {"input", marker}} {
			if err := w.WriteHeader(&tar.Header{Name: f.name, Size: int64(len(f.body)), Typeflag: tar.TypeReg}); err != nil {
				t.Fatal(err)
			}
			_, _ = io.WriteString(w, f.body)
		}
		if err := errors.Join(w.Close(), confidential.Seal(&sealed, &plain, secret, confidential.JobStream),
			os.WriteFile(filepath.Join(in, "input"), sealed.Bytes(), 0o600)); err != nil {
			t.Fatal(err)
		}
		logs, err := c.Run(ctx, Spec{Name: name, Image: image, CPU: cpus, MemMB: 128, InDir: in, OutDir: out,
			Unlock: func(_ context.Context, raw []byte) ([]byte, error) {
				var e confidential.Evidence
				if err := json.Unmarshal(raw, &e); err != nil {
					return nil, err
				}
				if snp {
					machine, err := verify.Check(ctx, e, cpus, known, verify.Options())
					if err != nil {
						return nil, err
					}
					t.Logf("checked: %s, chip %s", machine.Processor, machine.Chip)
				} else if len(e.Report) != 0 {
					t.Error("a report without an AMD processor")
				}
				return unlock(e)
			}})
		if err != nil {
			return logs, nil, err
		}
		result, err := os.ReadFile(filepath.Join(out, "result"))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(result, []byte(strings.ToUpper(marker))) || bytes.Contains(result, []byte(marker)) {
			t.Error("the machine's owner can read the result")
		}
		opened, err := confidential.Open(bytes.NewReader(result), secret, confidential.ResultStream)
		if err != nil {
			t.Fatal(err)
		}
		files, r := map[string]string{}, tar.NewReader(opened)
		for {
			h, err := r.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(r)
			files[h.Name] = string(b)
		}
		return logs, files, nil
	}
	give := func(e confidential.Evidence) ([]byte, error) { return confidential.Wrap(e.Key, secret) }

	t.Run("a job", func(t *testing.T) {
		script := `set -e; tr a-z A-Z < /in/input > /out/result; echo "said $WORD"; id -u; nproc; ls /sys/class/net; ls /sys/kernel/config
			touch /x 2>/dev/null && echo "root is writable"; head -c1 /dev/vdb 2>/dev/null && echo "sees the disk"; true`
		logs, files, err := run(t, "a", confidential.Job{Image: helperImage, Command: []string{"sh", "-c", script}, Env: []string{"WORD=hello"}, MemMB: 128, Result: 1 << 20}, helperImage, give)
		if err != nil {
			t.Fatal(err)
		}
		if logs != "" {
			t.Errorf("the owner sees: %q", logs)
		}
		if files["result"] != strings.ToUpper(marker) || files["log"] != "said hello\n65534\n2\nlo\n" || !strings.Contains(files["status.json"], `"exit":0`) {
			t.Errorf("%q", files)
		}
	})
	t.Run("a job that fails", func(t *testing.T) {
		_, files, err := run(t, "b", confidential.Job{Image: helperImage, Command: []string{"sh", "-c", "echo why; exit 3"}, MemMB: 128, Result: 1 << 20}, helperImage, give)
		if err != nil || files["log"] != "why\n" || !strings.Contains(files["status.json"], `"exit":3`) {
			t.Errorf("%v %q", err, files)
		}
	})
	t.Run("a wrong key", func(t *testing.T) {
		_, _, err := run(t, "c", confidential.Job{Image: helperImage, MemMB: 128, Result: 1 << 20}, helperImage,
			func(e confidential.Evidence) ([]byte, error) { return confidential.Wrap(e.Key, make([]byte, 32)) })
		if err == nil || !strings.Contains(err.Error(), "cannot be opened") {
			t.Errorf("%v", err)
		}
	})
	t.Run("another image than the sealed one", func(t *testing.T) {
		other := "busybox@sha256:" + strings.Repeat("1", 64)
		_, _, err := run(t, "d", confidential.Job{Image: other, MemMB: 128, Result: 1 << 20}, helperImage, give)
		if err == nil || !strings.Contains(err.Error(), "did not deliver") {
			t.Errorf("%v", err)
		}
	})
	t.Run("no key", func(t *testing.T) {
		_, _, err := run(t, "e", confidential.Job{Image: helperImage, MemMB: 128, Result: 1 << 20}, helperImage,
			func(confidential.Evidence) ([]byte, error) { return nil, errors.New("refused") })
		if err == nil || !strings.Contains(err.Error(), "refused") {
			t.Errorf("%v", err)
		}
	})
	// The owner searches the running virtual machine's memory for the input. Without
	// encryption it must be there, or this search would prove nothing.
	t.Run("the owner reads the memory", func(t *testing.T) {
		over, found := make(chan struct{}), make(chan int, 1)
		searches := 0
		_, files, err := run(t, "f", confidential.Job{Image: helperImage, Command: []string{"sh", "-c", "v=$(cat /in/input); sleep 30; echo ${#v}"}, MemMB: 128, Result: 1 << 20}, helperImage,
			func(e confidential.Evidence) ([]byte, error) {
				go func() {
					n := 0
					for {
						select {
						case <-over:
							found <- n
							return
						case <-time.After(3 * time.Second):
							hits, read := searchGuest([]byte(marker))
							if n += hits; read > 256<<20 {
								searches++
							}
						}
					}
				}()
				return give(e)
			})
		close(over)
		if err != nil || files["log"] != strconv.Itoa(len(marker))+"\n" {
			t.Fatalf("%v %q", err, files)
		}
		n := <-found
		t.Logf("%d searches, found %d times", searches, n)
		if searches == 0 || snp == (n > 0) {
			t.Errorf("found the input %d times in %d searches", n, searches)
		}
	})
	if !snp {
		return
	}
	for _, cpus = range []int{1, 16, confidential.MaxCPU} {
		if cpus > goruntime.NumCPU() {
			t.Logf("not tested with %d CPUs: this server has fewer", cpus)
			continue
		}
		t.Run(strconv.Itoa(cpus)+" CPUs", func(t *testing.T) {
			_, files, err := run(t, "cpus", confidential.Job{Image: helperImage, Command: []string{"nproc"}, MemMB: 128, Result: 1 << 20}, helperImage, give)
			if err != nil || files["log"] != strconv.Itoa(cpus)+"\n" {
				t.Errorf("%v %q", err, files)
			}
		})
	}
	cpus = 1
	t.Run("evidence with another key", func(t *testing.T) {
		e, err := c.Evidence(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := verify.Check(ctx, e, 1, known, verify.Options()); err != nil {
			t.Fatal(err)
		}
		mine, err := confidential.NewGuestKey()
		if err != nil {
			t.Fatal(err)
		}
		e.Key = mine.Public()
		if _, err := verify.Check(ctx, e, 1, known, verify.Options()); err == nil {
			t.Error("accepted")
		}
	})
	// The owner starts something else than what is published.
	raw, err := os.ReadFile(filepath.Join(dir, "initrd"))
	if err != nil {
		t.Fatal(err)
	}
	changed := filepath.Join(t.TempDir(), "changed")
	if err := os.WriteFile(changed, append(raw, make([]byte, 512)...), 0o600); err != nil {
		t.Fatal(err)
	}
	policy := func(p uint64) string { return "policy=0x" + strconv.FormatUint(p, 16) + "," }
	for _, a := range []struct{ name, from, to, want string }{
		{"debugging allowed", policy(confidential.Policy), policy(confidential.Policy | 1<<19), "other rules"},
		{"hyperthreading allowed", policy(confidential.Policy), policy(confidential.Policy | 1<<16), "other rules"},
		{"another kernel line", confidential.CommandLine, confidential.CommandLine + " quiet", "published ComputeMesh guest"},
		{"another program", filepath.Join(dir, "initrd"), changed, "published ComputeMesh guest"},
	} {
		t.Run(a.name, func(t *testing.T) {
			changeQEMU(t, a.from, a.to)
			e, err := c.Evidence(ctx)
			if err != nil {
				t.Fatal("it did not start, so this shows nothing: ", err)
			}
			if _, err := verify.Check(ctx, e, 1, known, verify.Options()); err == nil || !strings.Contains(err.Error(), a.want) {
				t.Errorf("not refused as expected: %v", err)
			}
		})
	}
}

// changeQEMU puts a program before QEMU that changes one of its arguments.
func changeQEMU(t *testing.T, from, to string) {
	real, err := exec.LookPath("qemu-system-x86_64")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := `#!/bin/bash
a=(); hit=0
for x in "$@"; do y=${x/"$MESH_FROM"/"$MESH_TO"}; [ "$x" = "$y" ] || hit=1; a+=("$y"); done
[ $hit = 1 ] || { echo "nothing to change"; exit 1; }
exec "$MESH_QEMU" "${a[@]}"
`
	if err := os.WriteFile(filepath.Join(dir, "qemu-system-x86_64"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MESH_FROM", from)
	t.Setenv("MESH_TO", to)
	t.Setenv("MESH_QEMU", real)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
}

// searchGuest looks for text in all memory of the QEMU processes this test
// started, and returns how often it is there and how much was read.
func searchGuest(text []byte) (hits int, read int64) {
	stats, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, p := range stats {
		stat, _ := os.ReadFile(p)
		_, after, _ := strings.Cut(string(stat), ") ")
		f := strings.Fields(after)
		if len(f) < 2 || f[1] != strconv.Itoa(os.Getpid()) || !strings.Contains(string(stat), "(qemu-system") {
			continue
		}
		at := filepath.Dir(p)
		maps, _ := os.ReadFile(at + "/maps")
		mem, err := os.Open(at + "/mem")
		if err != nil {
			continue
		}
		buf := make([]byte, 4<<20)
		for line := range strings.Lines(string(maps)) {
			var from, to int64
			if _, err := fmt.Sscanf(line, "%x-%x", &from, &to); err != nil {
				continue // the kernel's own page
			}
			for ; from < to; from += int64(len(buf) - len(text)) {
				n, _ := mem.ReadAt(buf[:min(int64(len(buf)), to-from)], from)
				read += int64(n)
				hits += bytes.Count(buf[:n], text)
			}
		}
		mem.Close()
	}
	return hits, read
}
