// Command mesh is the customer CLI, plus pause and resume for owners.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"time"

	"computemesh/internal/api"
	"computemesh/internal/kube"
	"computemesh/internal/store"
)

const usage = `usage:
  mesh submit -image IMAGE@sha256:... [-input FILE] [-cpu 1 -mem 512 -disk 1024 -timeout 3600] [-- command...]
  mesh map -type TYPE -input FILE -parts N [-header]   (split lines, run in parallel, merge)
  mesh status ID | logs ID | output ID | cancel ID
  mesh kube ID            (use a rented cluster with kubectl from this computer)
  mesh confidential seal | run | open   (a job no one else can read; see mesh confidential)
  mesh pause | resume`

var server = "http://127.0.0.1:8080"

func call(method, url string, body []byte) []byte {
	req, err := http.NewRequest(method, server+url, bytes.NewReader(body))
	if err != nil {
		log.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("MESH_API_KEY"))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Fatal(err)
	}
	defer res.Body.Close()
	out, err := io.ReadAll(res.Body)
	if err != nil {
		log.Fatal(err)
	}
	if res.StatusCode >= 300 {
		log.Fatalf("%s: %s", res.Status, out)
	}
	return out
}

func main() {
	log.SetFlags(0)
	if len(os.Args) < 2 {
		log.Fatal(usage)
	}
	cmd, args := os.Args[1], os.Args[2:]
	if s := os.Getenv("MESH_SERVER"); s != "" {
		server = s
	}
	switch cmd {
	case "pause", "resume":
		home, err := os.UserHomeDir()
		if err != nil {
			log.Fatal(err)
		}
		dir := filepath.Join(home, ".computemesh")
		if cmd == "pause" {
			if err = os.MkdirAll(dir, 0o700); err == nil {
				err = os.WriteFile(filepath.Join(dir, "paused"), nil, 0o600)
			}
		} else if err = os.Remove(filepath.Join(dir, "paused")); os.IsNotExist(err) {
			err = nil
		}
		if err != nil {
			log.Fatal(err)
		}
	case "submit":
		f := flag.NewFlagSet("submit", flag.ExitOnError)
		var j store.Job
		f.StringVar(&j.Image, "image", "", "image pinned by digest")
		kind := f.String("type", "", "embeddings, pdf-text, ocr, python, sql, csv-to-jsonl, classify, evaluate or video-720p")
		query := f.String("sql", "", "query for -type sql; the input file is the table \"input\"")
		format := f.String("format", "csv", "result of -type sql: csv, json or parquet")
		input := f.String("input", "", "input file")
		f.IntVar(&j.CPU, "cpu", 1, "CPUs")
		f.IntVar(&j.MemMB, "mem", 512, "memory MB")
		f.Int64Var(&j.Target, "node", 0, "machine ID; 0 picks any that fits")
		f.StringVar(&j.Name, "name", "", "job name")
		f.IntVar(&j.GPUs, "gpu", 0, "NVIDIA GPUs")
		f.IntVar(&j.DiskMB, "disk", 1024, "disk MB")
		f.IntVar(&j.TimeoutS, "timeout", 3600, "seconds")
		f.StringVar(&j.Arch, "arch", goruntime.GOARCH, "node architecture")
		_ = f.Parse(args)
		j.Command = f.Args()
		if *query != "" {
			j.Env = append(j.Env, "SQL="+*query, "FORMAT="+*format)
		}
		var data []byte
		if *input != "" {
			var err error
			if data, err = os.ReadFile(*input); err != nil {
				log.Fatal(err)
			}
		}
		body, _ := json.Marshal(api.SubmitRequest{Job: j, Type: *kind, Input: data})
		fmt.Printf("%s", call("POST", "/v1/jobs", body))
	case "map":
		f := flag.NewFlagSet("map", flag.ExitOnError)
		kind := f.String("type", "", "job type that processes one line at a time")
		input := f.String("input", "", "input file")
		parts := f.Int("parts", 2, "number of jobs, 1-50")
		header := f.Bool("header", false, "repeat the first line in every part (CSV header, labels)")
		_ = f.Parse(args)
		data, err := os.ReadFile(*input)
		if err != nil || *kind == "" || *parts < 1 || *parts > 50 {
			log.Fatal(usage)
		}
		var ids []string
		for _, chunk := range split(data, *parts, *header) {
			j := store.Job{CPU: 1, MemMB: 512, DiskMB: 1024, TimeoutS: 3600, Arch: goruntime.GOARCH}
			body, _ := json.Marshal(api.SubmitRequest{Job: j, Type: *kind, Input: chunk})
			var r struct{ ID int64 }
			if err := json.Unmarshal(call("POST", "/v1/jobs", body), &r); err != nil {
				log.Fatal(err)
			}
			ids = append(ids, strconv.FormatInt(r.ID, 10))
		}
		log.Printf("submitted jobs %v", ids)
		// Collect in submission order so the merged result keeps the input order.
		for _, id := range ids {
			for {
				var r struct {
					State     string `json:"state"`
					OutputURL string `json:"output_url"`
				}
				if err := json.Unmarshal(call("GET", "/v1/jobs/"+id, nil), &r); err != nil {
					log.Fatal(err)
				}
				if r.State == "failed" || r.State == "cancelled" {
					log.Fatalf("job %s %s: see mesh logs %s", id, r.State, id)
				}
				if r.State == "succeeded" {
					os.Stdout.Write(call("GET", r.OutputURL, nil))
					break
				}
				time.Sleep(3 * time.Second)
			}
		}
	case "confidential":
		if err := confidentialCommand(args); err != nil {
			log.Fatal(err)
		}
	case "kube":
		if len(args) != 1 {
			log.Fatal(usage)
		}
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil {
			log.Fatal(usage)
		}
		config := string(call("GET", fmt.Sprintf("/v1/jobs/%d/kubeconfig", id), nil))
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			log.Fatal(err)
		}
		file := fmt.Sprintf("cluster-%d.kubeconfig", id)
		if err := os.WriteFile(file, []byte(kube.Point(config, l.Addr().(*net.TCPAddr).Port)), 0o600); err != nil {
			log.Fatal(err)
		}
		log.Printf("connected. In another terminal:\n  kubectl --kubeconfig %s get pods\nPress Ctrl+C to disconnect.", file)
		if err := kube.Forward(context.Background(), l, server, os.Getenv("MESH_API_KEY"), id, func(err error) { log.Print(err) }); err != nil {
			log.Fatal(err)
		}
	case "status", "logs", "output", "cancel":
		if len(args) != 1 {
			log.Fatal(usage)
		}
		if _, err := strconv.ParseInt(args[0], 10, 64); err != nil {
			log.Fatal(usage)
		}
		url := "/v1/jobs/" + args[0]
		switch cmd {
		case "status":
			fmt.Printf("%s", call("GET", url, nil))
		case "logs":
			os.Stdout.Write(call("GET", url+"/logs", nil))
		case "cancel":
			call("POST", url+"/cancel", nil)
		case "output":
			var r struct {
				OutputURL string `json:"output_url"`
			}
			if err := json.Unmarshal(call("GET", url, nil), &r); err != nil || r.OutputURL == "" {
				log.Fatal("no output yet")
			}
			os.Stdout.Write(call("GET", r.OutputURL, nil))
		}
	default:
		log.Fatal(usage)
	}
}
