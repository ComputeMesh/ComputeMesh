package mcp

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHosted(t *testing.T) {
	var submitted int
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/me":
			_, _ = io.WriteString(w, `{}`)
		case "/v1/jobs":
			if r.Method == http.MethodGet {
				_, _ = io.WriteString(w, `[{"id":7,"name":"report","state":"failed","command":["curl","-H","token"]}]`)
				return
			}
			submitted++
			_, _ = io.WriteString(w, `{"id":1}`)
		case "/v1/enroll-tokens":
			_, _ = io.WriteString(w, `{"token":"abc123"}`)
		case "/v1/jobs/1":
			_, _ = io.WriteString(w, `{"state":"succeeded","output_url":"http://169.254.169.254/x"}`)
		}
	})
	send := func(h http.Handler, key, origin, body string) (int, string) {
		r := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+key)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	call := func(name, args string) string {
		return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `}}`
	}
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	open, quiet := HTTP(app, false), HTTP(app, true)

	if code, _ := send(open, "bad", "", list); code != http.StatusUnauthorized {
		t.Error("wrong key:", code)
	}
	if code, _ := send(open, "good", "https://evil.example", list); code != http.StatusForbidden {
		t.Error("other origin:", code)
	}
	if code, _ := send(open, "good", "", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != http.StatusAccepted {
		t.Error("notification:", code)
	}
	if _, out := send(open, "good", "", list); !strings.Contains(out, "submit_job") || strings.Contains(out, "input_file") || strings.Contains(out, "save_to") {
		t.Error("tools:", out)
	}
	if _, out := send(quiet, "good", "", call("list_jobs", `{"state":"failed"}`)); !strings.Contains(out, "report") || strings.Contains(out, "curl") {
		t.Error("job list:", out)
	}
	if _, out := send(quiet, "good", "", call("add_machine", `{}`)); !strings.Contains(out, "https://example.com/install.sh | sh -s -- https://example.com abc123") {
		t.Error("add machine:", out)
	}
	for _, args := range []string{`{"method":"GET","path":"http://169.254.169.254/v1/x"}`, `{"method":"GET","path":"//evil.example/v1/x"}`,
		`{"method":"GET","path":"/v1/../metrics"}`, `{"method":"POST","path":"/v1/jobs"}`} {
		if _, out := send(open, "good", "", call("api_request", args)); !strings.Contains(out, `"isError":true`) || submitted != 0 {
			t.Error("api_request:", args, out)
		}
	}
	// The server's own files and addresses users supply stay out of reach.
	for _, c := range []string{call("submit_job", `{"input_file":"/etc/hosts"}`), call("job_result", `{"job_id":1,"save_to":"/tmp/x"}`), call("job_result", `{"job_id":1}`)} {
		if _, out := send(open, "good", "", c); !strings.Contains(out, `"isError":true`) {
			t.Error("allowed:", c, out)
		}
	}
	if _, out := send(quiet, "good", "", list); strings.Contains(out, "input_text") || strings.Contains(out, "job_result") || !strings.Contains(out, "input_object") {
		t.Error("signal-only tools:", out)
	}
	if _, out := send(quiet, "good", "", call("submit_job", `{"input_text":"x"}`)); !strings.Contains(out, `"isError":true`) || submitted != 0 {
		t.Error("signal-only submit:", out)
	}
	for range maxJobs + 2 {
		send(open, "good", "", call("submit_job", `{"input_text":"x"}`))
	}
	if submitted != maxJobs {
		t.Error("jobs submitted:", submitted)
	}
}
