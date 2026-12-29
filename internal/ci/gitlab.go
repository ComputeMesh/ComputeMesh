package ci

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"computemesh/internal/store"
)

// GitLabImage is GitLab's official runner, pinned by digest.
const GitLabImage = "gitlab/gitlab-runner@sha256:38e4920459df37a1ead36c8d02116c876e584134ce99bfe7dea2e50e7d81afdf"

var (
	ErrGitLabToken  = errors.New("GitLab rejected the token: it needs the read_api and create_runner scopes and the Maintainer role")
	ErrGitLabRepo   = errors.New("project not found: use GROUP/PROJECT and give the token access to it")
	ErrGitLabPublic = errors.New("this project is not private: others could run code on your machine through a merge request")
)

var projectPath = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*(/[A-Za-z0-9_][A-Za-z0-9_.-]*)+$`)

// ValidProject reports whether s is a GitLab project path.
func ValidProject(s string) bool { return projectPath.MatchString(s) }

// GitLab serves one project.
type GitLab struct {
	URL, Token   string // GitLab address and access token
	Project, Tag string
	RunnerToken  string // the runner registered for this project
	Job          store.Job
	Seen         map[int64]bool // GitLab jobs that already have a runner
	Client       *http.Client   // nil uses a plain client
	Deploy       func(context.Context, store.Job) error
}

func (g *GitLab) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.URL+"/api/v4"+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+g.Token)
	req.Header.Set("Content-Type", "application/json")
	client := g.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach GitLab: %w", err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return ErrGitLabToken
	case res.StatusCode == http.StatusNotFound:
		return ErrGitLabRepo
	case res.StatusCode >= 300:
		return fmt.Errorf("GitLab answered %s", res.Status)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, maxReply)).Decode(out)
}

func (g *GitLab) project() string { return "/projects/" + url.PathEscape(g.Project) }

// private returns the project's ID, refusing projects others can see.
func (g *GitLab) private(ctx context.Context) (int64, error) {
	var p struct {
		ID         int64  `json:"id"`
		Visibility string `json:"visibility"`
	}
	if err := g.call(ctx, "GET", g.project(), nil, &p); err != nil {
		return 0, err
	}
	if p.Visibility != "private" {
		return 0, ErrGitLabPublic
	}
	return p.ID, nil
}

// Register creates the project runner that builds use, and returns its token.
func (g *GitLab) Register(ctx context.Context) (string, error) {
	id, err := g.private(ctx)
	if err != nil {
		return "", err
	}
	var runner struct {
		Token string `json:"token"`
	}
	err = g.call(ctx, "POST", "/user/runners", map[string]any{"runner_type": "project_type", "project_id": id,
		"tag_list": g.Tag, "run_untagged": false, "description": "ComputeMesh"}, &runner)
	if err == nil && runner.Token == "" {
		err = errors.New("GitLab returned no runner token")
	}
	return runner.Token, err
}

// Unregister removes the runner; the runner's own token authorises it.
func (g *GitLab) Unregister(ctx context.Context) error {
	return g.call(ctx, "DELETE", "/runners", map[string]string{"token": g.RunnerToken}, nil)
}

// Poll looks once for pending jobs with our tag.
func (g *GitLab) Poll(ctx context.Context) error {
	if _, err := g.private(ctx); err != nil { // it may have been opened up
		return err
	}
	var jobs []struct {
		ID   int64    `json:"id"`
		Name string   `json:"name"`
		Tags []string `json:"tag_list"`
	}
	if err := g.call(ctx, "GET", g.project()+"/jobs?scope[]=pending&per_page=100", nil, &jobs); err != nil {
		return err
	}
	for _, j := range jobs {
		if g.Seen[j.ID] || !slices.Contains(j.Tags, g.Tag) {
			continue
		}
		job := g.Job
		job.Name = strings.ToValidUTF8(fmt.Sprintf("CI %.40s: %.50s", g.Project, j.Name), "")
		job.Image, job.Network = GitLabImage, true
		// The image's entry point is gitlab-runner: take one job, then exit.
		job.Command = []string{"run-single", "--max-builds", "1", "--wait-timeout", "120"}
		job.Env = []string{"CI_SERVER_URL=" + g.URL, "CI_SERVER_TOKEN=" + g.RunnerToken,
			"RUNNER_EXECUTOR=shell", "RUNNER_BUILDS_DIR=/tmp/builds", "RUNNER_CACHE_DIR=/tmp/cache"}
		if err := g.Deploy(ctx, job); err != nil {
			return err
		}
		g.Seen[j.ID] = true
	}
	return nil
}
