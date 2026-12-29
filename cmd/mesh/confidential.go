package main

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"computemesh/internal/api"
	"computemesh/internal/confidential"
	"computemesh/internal/confidential/verify"
	"computemesh/internal/store"
)

const confidentialUsage = `usage:
  mesh confidential seal -image IMAGE@sha256:... [-input FILE] [-env KEY=VALUE] [-cpu 1 -mem 512] -o job.sealed [-- command...]
      encrypts a job on this computer; writes job.sealed and job.sealed.key
  mesh confidential run -key job.sealed.key [-input-object NAME | -input-url URL] [-output-object NAME | -output-url URL]
      starts it, checks the machine's proof, hands over the key and waits; without
      an input name or link, job.sealed is uploaded
  mesh confidential open -key job.sealed.key RESULT > result
      decrypts a result you downloaded yourself

Keep the .key file secret and do not lose it: nobody else can open the job or its result`

// sealedKey is the file that stays with the customer.
type sealedKey struct {
	Secret []byte `json:"secret"`
	Image  string `json:"image"`
	CPU    int    `json:"cpu"`
	MemMB  int    `json:"mem_mb"`
}

// maxSealedResult leaves room for the logs and the seal below the server's limit
// for an uploaded result.
const maxSealedResult = 95 << 20

func confidentialCommand(args []string) error {
	if len(args) == 0 {
		return errors.New(confidentialUsage)
	}
	switch args[0] {
	case "seal":
		return sealJob(args[1:])
	case "run":
		return runSealed(args[1:])
	case "open":
		f := flag.NewFlagSet("open", flag.ExitOnError)
		keyFile := f.String("key", "", "the job's key file")
		_ = f.Parse(args[1:])
		if f.NArg() != 1 {
			return errors.New(confidentialUsage)
		}
		key, err := readKey(*keyFile)
		if err != nil {
			return err
		}
		in, err := os.Open(f.Arg(0))
		if err != nil {
			return err
		}
		defer in.Close()
		return openResult(in, key.Secret, os.Stdout, os.Stderr)
	}
	return errors.New(confidentialUsage)
}

func readKey(path string) (k sealedKey, err error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return k, err
	}
	if json.Unmarshal(raw, &k) != nil || len(k.Secret) != 32 {
		return k, fmt.Errorf("%s is not a key file of a sealed job", path)
	}
	return k, nil
}

type list []string

func (l *list) String() string     { return strings.Join(*l, ",") }
func (l *list) Set(v string) error { *l = append(*l, v); return nil }

func sealJob(args []string) (err error) {
	f := flag.NewFlagSet("seal", flag.ExitOnError)
	var env list
	image := f.String("image", "", "public image pinned by digest")
	input := f.String("input", "", "input file")
	out := f.String("o", "", "where to write the sealed job")
	cpu := f.Int("cpu", 1, "CPUs")
	mem := f.Int("mem", 512, "memory MB")
	most := f.Int64("max-result", maxSealedResult>>20, "largest result, MB; more than the default needs your own storage")
	f.Var(&env, "env", "KEY=VALUE, sealed with the job; may be repeated")
	_ = f.Parse(args)
	if _, _, _, err := confidential.ParseImage(*image); err != nil {
		return err
	}
	if *out == "" || *cpu < 1 || *cpu > confidential.MaxCPU || *mem < 16 || *most < 1 {
		return errors.New(confidentialUsage)
	}
	in, err := os.Open(os.DevNull)
	if *input != "" {
		in, err = os.Open(*input)
	}
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	size := st.Size()
	if *input == "" {
		size = 0
	} else if !st.Mode().IsRegular() {
		return errors.New("the input must be a file")
	}
	job, err := json.Marshal(confidential.Job{Image: *image, Command: f.Args(), Env: env, MemMB: *mem, Result: *most << 20})
	if err != nil {
		return err
	}
	key := sealedKey{Secret: make([]byte, 32), Image: *image, CPU: *cpu, MemMB: *mem}
	_, _ = rand.Read(key.Secret) // never fails
	raw, err := json.MarshalIndent(key, "", "  ")
	if err != nil {
		return err
	}
	// Never over an older key: that job could not be opened any more.
	keyFile, err := os.OpenFile(*out+".key", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = keyFile.Write(append(raw, '\n'))
	if err := errors.Join(err, keyFile.Close()); err != nil {
		return err
	}
	to, err := os.OpenFile(*out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return errors.Join(err, os.Remove(*out+".key"))
	}
	r, w := io.Pipe()
	go func() {
		t := tar.NewWriter(w)
		add := func(name string, size int64, from io.Reader) error {
			if err := t.WriteHeader(&tar.Header{Name: name, Mode: 0o444, Size: size, Typeflag: tar.TypeReg}); err != nil {
				return err
			}
			_, err := io.CopyN(t, from, size)
			return err
		}
		err := add("job.json", int64(len(job)), strings.NewReader(string(job)))
		if err == nil {
			err = add("input", size, in)
		}
		if err == nil {
			err = t.Close()
		}
		w.CloseWithError(err)
	}()
	err = confidential.Seal(to, r, key.Secret, confidential.JobStream)
	r.Close()
	if err := errors.Join(err, to.Close()); err != nil {
		return errors.Join(err, os.Remove(*out), os.Remove(*out+".key"))
	}
	log.Printf("sealed: %s\nkey:    %s.key (keep it secret; without it nobody can open the job or its result)", *out, *out)
	return nil
}

// request talks to the server without ending the program, so a short network
// problem does not lose a running job.
func request(method, path string, body, out any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(method, server+path, strings.NewReader(string(raw)))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("MESH_API_KEY"))
	client := http.Client{Timeout: 10 * time.Minute}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		said, _ := io.ReadAll(io.LimitReader(res.Body, 1000))
		return refused{fmt.Errorf("%s: %s", res.Status, strings.TrimSpace(string(said))), res.StatusCode}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

type refused struct {
	error
	status int
}

func runSealed(args []string) error {
	f := flag.NewFlagSet("run", flag.ExitOnError)
	keyFile := f.String("key", "", "the job's key file")
	out := f.String("o", "result", "where to write the decrypted result")
	j := store.Job{Confidential: true, Arch: "amd64"}
	f.StringVar(&j.InputObject, "input-object", "", "the sealed job in your connected storage")
	f.StringVar(&j.OutputObject, "output-object", "", "where to save the sealed result in your connected storage")
	f.StringVar(&j.InputURL, "input-url", "", "a signed link to the sealed job")
	f.StringVar(&j.OutputURL, "output-url", "", "a signed upload link for the sealed result")
	f.Int64Var(&j.Target, "node", 0, "machine ID; 0 picks any that fits")
	f.StringVar(&j.Name, "name", "", "job name, visible to the server")
	f.StringVar(&j.Country, "country", "", "only machines in this country, or EU")
	f.IntVar(&j.DiskMB, "disk", 1024, "disk MB, at least the size of the sealed job and result")
	f.IntVar(&j.TimeoutS, "timeout", 3600, "seconds")
	_ = f.Parse(args)
	key, err := readKey(*keyFile)
	if err != nil {
		return err
	}
	known, err := confidential.Published()
	if err != nil {
		return err
	}
	if len(known.Guests) == 0 {
		return errors.New("this version of mesh knows no confidential guest yet")
	}
	if _, err := os.Stat(*out); err == nil {
		return fmt.Errorf("%s exists already; choose another name with -o", *out)
	}
	j.Image, j.CPU, j.MemMB = key.Image, key.CPU, key.MemMB
	req := api.SubmitRequest{Job: j}
	if j.InputObject == "" && j.InputURL == "" {
		if req.Input, err = os.ReadFile(strings.TrimSuffix(*keyFile, ".key")); err != nil {
			return err
		}
	}
	var made struct{ ID int64 }
	if err := request("POST", "/v1/jobs", req, &made); err != nil {
		return err
	}
	log.Printf("job %d is waiting for a confidential machine. Keep this running: it holds the key.", made.ID)
	job := "/v1/jobs/" + strconv.FormatInt(made.ID, 10)
	url, err := waitSealed(job, func(e confidential.Evidence) ([]byte, error) {
		machine, err := verify.Check(context.Background(), e, key.CPU, known, verify.Options())
		if err != nil {
			return nil, err
		}
		log.Printf("checked: genuine %s (chip %s) running the published guest", machine.Processor, machine.Chip)
		return confidential.Wrap(e.Key, key.Secret)
	})
	if err != nil {
		return err
	}
	if url == "" {
		log.Print("finished. Download the sealed result, then run: mesh confidential open -key " + *keyFile + " RESULT > result")
		return nil
	}
	res, err := http.Get(url)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("downloading the sealed result: %s", res.Status)
	}
	// Under its own name only when it was opened to the end.
	part, err := os.CreateTemp(filepath.Dir(*out), ".result-")
	if err != nil {
		return err
	}
	defer os.Remove(part.Name())
	if err := errors.Join(openResult(res.Body, key.Secret, part, os.Stderr), part.Close()); err != nil {
		return err
	}
	if err := os.Rename(part.Name(), *out); err != nil {
		return err
	}
	log.Printf("result: %s", *out)
	return nil
}

// waitSealed follows a job to its end. Each machine that takes it must pass
// release before it gets the key. It returns where the sealed result is.
func waitSealed(job string, release func(confidential.Evidence) ([]byte, error)) (string, error) {
	const every = 3 * time.Second
	for failures := 0; ; time.Sleep(every) {
		var now struct {
			State     string `json:"state"`
			OutputURL string `json:"output_url"`
			Logs      string `json:"logs"`
		}
		var shown struct {
			Lease    int64  `json:"lease"`
			Evidence []byte `json:"evidence"`
		}
		err := request("GET", job, nil, &now)
		if err == nil && (now.State == "assigned" || now.State == "running") {
			err = request("GET", job+"/evidence", nil, &shown)
		}
		if err != nil {
			var no refused
			if failures++; failures > 100 || errors.As(err, &no) && no.status < 500 {
				return "", err
			}
			continue
		}
		failures = 0
		switch now.State {
		case "succeeded":
			if at, err := url.Parse(now.OutputURL); err == nil && now.OutputURL != "" && at.Host == "" {
				now.OutputURL = server + now.OutputURL
			}
			return now.OutputURL, nil
		case "failed", "cancelled":
			return "", fmt.Errorf("the job %s: %s", now.State, strings.TrimSpace(now.Logs))
		}
		if len(shown.Evidence) == 0 {
			continue
		}
		var e confidential.Evidence
		err = json.Unmarshal(shown.Evidence, &e)
		var wrapped []byte
		if err == nil {
			wrapped, err = release(e)
		}
		if err != nil {
			// No key for this machine. Stop rather than wait for it to give up.
			stop := request("POST", job+"/cancel", nil, nil)
			return "", errors.Join(fmt.Errorf("the machine did not pass the check, so it was not given the key and the job was cancelled: %w", err), stop)
		}
		if err := request("POST", job+"/key", map[string]any{"lease": shown.Lease, "key": wrapped}, nil); err != nil {
			var no refused
			if errors.As(err, &no) && no.status != http.StatusConflict && no.status < 500 {
				return "", err
			}
			continue // try again, or the job moved to another machine
		}
		log.Print("the machine has the key; the job is running")
	}
}

// openResult writes a job's result to out and what it printed to logs.
func openResult(from io.Reader, secret []byte, out, logs io.Writer) error {
	opened, err := confidential.Open(from, secret, confidential.ResultStream)
	if err != nil {
		return err
	}
	r := tar.NewReader(opened)
	var status struct {
		Exit  int    `json:"exit"`
		Error string `json:"error"`
	}
	status.Exit = -1
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		switch h.Name {
		case "log":
			_, err = io.Copy(logs, r)
		case "status.json":
			err = json.NewDecoder(r).Decode(&status)
		case "result":
			_, err = io.Copy(out, r)
		}
		if err != nil {
			return err
		}
	}
	// Only the end of the stream proves that nothing was cut off.
	if _, err := io.Copy(io.Discard, opened); err != nil {
		return err
	}
	if status.Error != "" {
		return fmt.Errorf("the job failed: %s", status.Error)
	}
	if status.Exit != 0 {
		return fmt.Errorf("the job's program ended with exit status %d", status.Exit)
	}
	return nil
}
