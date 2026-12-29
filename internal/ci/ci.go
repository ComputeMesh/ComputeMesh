// Package ci turns queued GitHub Actions jobs into one-time runner jobs.
package ci

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"computemesh/internal/store"
)

// RunnerImage is GitHub's official Actions runner, pinned by digest.
const RunnerImage = "ghcr.io/actions/actions-runner@sha256:c42d2486c3e48af611257202bf1616cceaa916d5b56d5a1c84a5a138d206e84f"

var (
	errExists = errors.New("already exists")
	ErrToken  = errors.New("GitHub rejected the token, or it lacks a permission")
	ErrRepo   = errors.New("repository not found: use OWNER/NAME and give the token access to it")
	ErrPublic = errors.New("this repository is public: anyone could run code on your machine through a pull request")
)

// maxReply keeps a server a user named from filling this one's memory.
const maxReply = 32 << 20

var repoName = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9_.-]+$`)

// ValidRepo reports whether s is a plain OWNER/NAME, safe to put in a URL.
func ValidRepo(s string) bool {
	return repoName.MatchString(s) && !strings.HasSuffix(s, "/.") && !strings.HasSuffix(s, "/..")
}

// Connector serves one repository.
type Connector struct {
	API, Token  string // GitHub API base URL and access token
	Repo, Label string
	Job         store.Job      // size of each runner
	Seen        map[int64]bool // GitHub jobs that already have a runner
	// Deploy queues the runner job on ComputeMesh.
	Deploy func(context.Context, store.Job) error
}

func (c *Connector) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.API+"/repos/"+c.Repo+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	res, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach GitHub: %w", err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusConflict:
		return errExists
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return ErrToken
	case res.StatusCode == http.StatusNotFound:
		return ErrRepo
	case res.StatusCode >= 300:
		return fmt.Errorf("GitHub answered %s", res.Status)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, maxReply)).Decode(out)
}

// Check verifies access, and refuses public repositories.
func (c *Connector) Check(ctx context.Context) error {
	var repo struct {
		Private bool `json:"private"`
	}
	if err := c.call(ctx, "GET", "", nil, &repo); err != nil {
		return err
	}
	if !repo.Private {
		return ErrPublic
	}
	// Needs the Administration permission, which starting runners needs too.
	return c.call(ctx, "GET", "/actions/runners?per_page=1", nil, nil)
}

// Poll looks once for queued jobs that ask for our label. Polling needs no
// public address, unlike a webhook.
func (c *Connector) Poll(ctx context.Context) error {
	if err := c.Check(ctx); err != nil { // it may have become public
		return err
	}
	for _, status := range []string{"queued", "in_progress"} {
		var runs struct {
			Runs []struct {
				ID int64 `json:"id"`
			} `json:"workflow_runs"`
		}
		if err := c.call(ctx, "GET", "/actions/runs?per_page=50&status="+status, nil, &runs); err != nil {
			return err
		}
		for _, run := range runs.Runs {
			var list struct {
				Jobs []struct {
					ID     int64    `json:"id"`
					Name   string   `json:"name"`
					Status string   `json:"status"`
					Labels []string `json:"labels"`
				} `json:"jobs"`
			}
			if err := c.call(ctx, "GET", fmt.Sprintf("/actions/runs/%d/jobs?per_page=100", run.ID), nil, &list); err != nil {
				return err
			}
			for _, j := range list.Jobs {
				if j.Status != "queued" || c.Seen[j.ID] || !slices.Contains(j.Labels, c.Label) {
					continue
				}
				if err := c.start(ctx, j.ID, j.Name); err != nil {
					return err
				}
				c.Seen[j.ID] = true
			}
		}
	}
	return nil
}

func (c *Connector) start(ctx context.Context, id int64, name string) error {
	var runner struct {
		Runner struct {
			ID int64 `json:"id"`
		} `json:"runner"`
		Config string `json:"encoded_jit_config"`
	}
	// The name is unique per job, so a restarted server does not start it twice.
	err := c.call(ctx, "POST", "/actions/runners/generate-jitconfig", map[string]any{
		"name": fmt.Sprintf("computemesh-%d", id), "runner_group_id": 1,
		"labels": []string{"self-hosted", c.Label}, "work_folder": "_work",
	}, &runner)
	if errors.Is(err, errExists) {
		return nil
	}
	if err != nil {
		return err
	}
	job := c.Job
	job.Name = strings.ToValidUTF8(fmt.Sprintf("CI %.40s: %.50s", c.Repo, name), "")
	job.Image, job.Network = RunnerImage, true
	// The configuration works for one job only.
	job.Env = []string{"JIT=" + runner.Config}
	job.Command = []string{"sh", "-c", `/home/runner/run.sh --jitconfig "$JIT"`}
	if err := c.Deploy(ctx, job); err != nil {
		_ = c.call(ctx, "DELETE", fmt.Sprintf("/actions/runners/%d", runner.Runner.ID), nil, nil)
		return err
	}
	return nil
}
