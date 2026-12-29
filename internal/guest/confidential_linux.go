package guest

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"computemesh/internal/confidential"
)

// Confidential is the only program in a confidential virtual machine, beside
// the customer's. It gives nobody a way in: no login, no network, no commands.
func Confidential() {
	if os.Getpid() != 1 {
		return // never on a real machine
	}
	if err := confidentialGuest(); err != nil {
		os.Stdout.WriteString("guest: " + err.Error() + "\n")
	}
	syscall.Sync()
	_ = syscall.Reboot(syscall.LINUX_REBOOT_CMD_RESTART)
	select {}
}

func confidentialGuest() error {
	const image = "/image"
	for _, m := range []struct{ kind, at, data string }{
		{"proc", "/proc", ""}, {"sysfs", "/sys", ""}, {"devtmpfs", "/dev", ""},
		{"configfs", "/sys/kernel/config", ""}, {"tmpfs", image, "mode=0755,size=90%"},
	} {
		if err := os.MkdirAll(m.at, 0o755); err != nil {
			return err
		}
		if err := syscall.Mount(m.kind, m.at, m.kind, 0, m.data); err != nil && !errors.Is(err, syscall.EBUSY) {
			return errors.New("mounting " + m.at + ": " + err.Error())
		}
	}
	ports, err := filepath.Glob("/dev/vport*")
	if err != nil || len(ports) != 1 {
		return errors.New("no way to talk to the host")
	}
	host, err := os.OpenFile(ports[0], os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer host.Close()
	say, hear := json.NewEncoder(host), json.NewDecoder(host)

	job, secret, err := receive(say, hear, image)
	if err != nil {
		return errors.Join(err, say.Encode(Message{Error: err.Error()}))
	}
	out, err := os.OpenFile("/dev/vdc", os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer out.Close()
	if err := errors.Join(syscall.Chroot(image), os.Chdir("/")); err != nil {
		return err
	}
	// From here on everything goes into the sealed result, errors too: the host
	// learns only that the job is over and how large its result is.
	logs := &tail{}
	status, err := guestRun(job, logs)
	if err != nil {
		status.Error = "inside the virtual machine: " + err.Error()
	}
	from, to := io.Pipe()
	go func() { to.CloseWithError(writeOutput(to, job, status, logs.b)) }()
	if err := errors.Join(confidential.Seal(out, from, secret, confidential.ResultStream), out.Sync()); err != nil {
		return errors.Join(errors.New("the result could not be written"), say.Encode(Message{Error: "the result could not be written"}))
	}
	size, err := out.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	return say.Encode(Message{Size: size})
}

// receive proves to the customer what this virtual machine is, gets the job's
// key in return, and lays the job out below root.
func receive(say *json.Encoder, hear *json.Decoder, root string) (spec Spec, secret []byte, err error) {
	var start, answer Message
	if err := hear.Decode(&start); err != nil {
		return spec, nil, err
	}
	key, err := confidential.NewGuestKey()
	if err != nil {
		return spec, nil, err
	}
	evidence := confidential.Evidence{Key: key.Public()}
	// Without a report the customer gives no key.
	if evidence.Report, evidence.Certs, err = report(confidential.ReportData(evidence.Key)); err != nil {
		os.Stdout.WriteString("guest: no report: " + err.Error() + "\n")
	}
	raw, err := json.Marshal(evidence)
	if err != nil {
		return spec, nil, err
	}
	if err := say.Encode(Message{Evidence: raw}); err != nil {
		return spec, nil, err
	}
	if err := hear.Decode(&answer); err != nil {
		return spec, nil, err
	}
	if secret, err = key.Unwrap(answer.Key); err != nil {
		return spec, nil, err
	}

	sealed, err := os.Open("/dev/vdb")
	if err != nil {
		return spec, nil, err
	}
	defer sealed.Close()
	opened, err := confidential.Open(io.LimitReader(sealed, start.Size), secret, confidential.JobStream)
	if err != nil {
		return spec, nil, err
	}
	files := tar.NewReader(opened)
	var job confidential.Job
	first, err := files.Next()
	if err != nil {
		return spec, nil, err
	}
	if first.Name != "job.json" || json.NewDecoder(files).Decode(&job) != nil {
		return spec, nil, errors.New("the sealed job is not readable")
	}
	_, _, digest, err := confidential.ParseImage(job.Image)
	if err != nil {
		return spec, nil, err
	}
	disk, err := os.Open("/dev/vda")
	if err != nil {
		return spec, nil, err
	}
	defer disk.Close()
	at, err := os.OpenRoot(root)
	if err != nil {
		return spec, nil, err
	}
	defer at.Close()
	image, err := confidential.Unpack(disk, digest, at)
	if err != nil {
		return spec, nil, err
	}
	// Whatever the image has at these names, a link included, makes way.
	for _, name := range []string{"proc", "sys", "dev", "tmp", "in", "out"} {
		if st, err := at.Lstat(name); err == nil && !st.IsDir() {
			if err := at.Remove(name); err != nil {
				return spec, nil, err
			}
		}
		if err := at.MkdirAll(name, 0o755); err != nil {
			return spec, nil, err
		}
	}
	if err := guestMounts(root); err != nil {
		return spec, nil, err
	}
	if h, err := files.Next(); err != nil || h.Name != "input" {
		return spec, nil, errors.New("the sealed job has no input")
	}
	input, err := os.OpenFile(root+"/in/input", os.O_CREATE|os.O_WRONLY, 0o444)
	if err != nil {
		return spec, nil, err
	}
	if _, err := io.Copy(input, files); err != nil {
		return spec, nil, err
	}
	if err := input.Close(); err != nil {
		return spec, nil, err
	}
	// Only the end of the stream proves that nothing was cut off.
	if _, err := io.Copy(io.Discard, opened); err != nil {
		return spec, nil, err
	}
	for _, m := range []string{root, root + "/in"} {
		if err := syscall.Mount("", m, "", syscall.MS_REMOUNT|syscall.MS_RDONLY|safeMount&^syscall.MS_NOSUID, ""); err != nil {
			return spec, nil, err
		}
	}
	command := job.Command
	if len(command) == 0 {
		command = image.Config.Cmd
	}
	return Spec{Command: append(append([]string{}, image.Config.Entrypoint...), command...),
		Env: append(append([]string{}, image.Config.Env...), job.Env...), Dir: image.Config.WorkingDir,
		MemMB: job.MemMB, Result: job.Result}, secret, nil
}

// report asks the processor to sign what this virtual machine is, with data.
func report(data [64]byte) (signed, certs []byte, err error) {
	const at = "/sys/kernel/config/tsm/report/mesh"
	if err := os.Mkdir(at, 0o700); err != nil {
		return nil, nil, err
	}
	defer os.Remove(at)
	if err := os.WriteFile(at+"/inblob", data[:], 0o200); err != nil {
		return nil, nil, err
	}
	if signed, err = os.ReadFile(at + "/outblob"); err != nil {
		return nil, nil, err
	}
	if by, err := os.ReadFile(at + "/provider"); err != nil || strings.TrimSpace(string(by)) != "sev_guest" {
		return nil, nil, errors.New("the report is not from an AMD processor")
	}
	// Optional: the customer can fetch them from AMD.
	if certs, err = os.ReadFile(at + "/auxblob"); err != nil {
		certs = nil
	}
	return signed, certs, nil
}
