package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"
)

// A streamed answer is passed on piece by piece as the model writes it, instead
// of being collected first.

const (
	maxStream = 32 << 20
	streamFor = 10 * time.Minute
)

type streamed struct {
	status int
	body   io.Reader
	done   chan struct{} // closed when the caller has had it all
}

// wantsStream follows the usual convention of model servers.
func wantsStream(body []byte) bool {
	var req struct {
		Stream bool `json:"stream"`
	}
	return json.Unmarshal(body, &req) == nil && req.Stream
}

// pass copies a streamed answer to the caller, sending each piece at once.
func pass(w http.ResponseWriter, got streamed) {
	defer close(got.done)
	h := w.Header()
	// Still never rendered: the model's output is untrusted.
	h.Set("Content-Type", "text/event-stream")
	if got.status >= 300 {
		h.Set("Content-Type", "application/json")
	}
	h.Set("Content-Disposition", "attachment")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // ask a proxy in front not to hold it back
	w.WriteHeader(got.status)
	control := http.NewResponseController(w)
	_ = control.Flush()
	buf := make([]byte, 16<<10)
	body := io.LimitReader(got.body, maxStream)
	for {
		n, err := body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil || control.Flush() != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// takeStream takes a streamed reply from the machine. Like takeReply, only for a
// request made to the job this machine holds.
func (s *Server) takeStream(w http.ResponseWriter, r *http.Request, node int64) {
	job, err := s.Sched.LeaseJob(r.Context(), pathID(r), node)
	if err != nil {
		fail(w, err)
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("ask"), 10, 64)
	status, _ := strconv.Atoi(r.URL.Query().Get("status"))
	if status < 200 || status > 599 {
		status = http.StatusBadGateway
	}
	s.relay.mu.Lock()
	p, ok := s.relay.waiting[id]
	ok = ok && p.job == job && p.stream != nil
	if ok {
		delete(s.relay.waiting, id)
	}
	s.relay.mu.Unlock()
	if !ok {
		http.Error(w, "no such request", http.StatusNotFound)
		return
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(streamFor))
	got := streamed{status, r.Body, make(chan struct{})}
	p.stream <- got
	// The body may only be read while this handler runs.
	<-got.done
}
