package api

import (
	"context"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// Requests to a model endpoint are passed to the machine over the connection
// the machine itself opened, so it never has to accept one.

const (
	maxAsk    = 1 << 20
	maxAnswer = 4 << 20
	askWait   = 2 * time.Minute
	pollWait  = 10 * time.Second
)

var endpointPath = regexp.MustCompile(`^[A-Za-z0-9/_.-]{0,200}$`)

// Ask is one request on its way to an endpoint.
type Ask struct {
	ID     int64  `json:"id"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Body   []byte `json:"body"`
	Stream bool   `json:"stream,omitempty"` // the caller wants it as it is written
}

// Answer is what the model server said.
type Answer struct {
	ID     int64  `json:"id"`
	Status int    `json:"status"`
	Body   []byte `json:"body"`
}

type pending struct {
	job    int64
	answer chan Answer
	stream chan streamed // nil unless a streamed answer was asked for
}

type relay struct {
	mu      sync.Mutex
	queues  map[int64]chan Ask // by job
	waiting map[int64]pending  // by request
	last    atomic.Int64
}

func (r *relay) queue(job int64) chan Ask {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.queues == nil {
		r.queues, r.waiting = map[int64]chan Ask{}, map[int64]pending{}
	}
	if r.queues[job] == nil {
		r.queues[job] = make(chan Ask, 32)
	}
	return r.queues[job]
}

// ask forwards a caller's request to a running endpoint and returns the answer.
func (s *Server) ask(w http.ResponseWriter, r *http.Request) {
	job := pathID(r)
	path := r.PathValue("path")
	j, err := s.Sched.Job(r.Context(), job)
	if err != nil {
		fail(w, err)
		return
	}
	if j.Endpoint == 0 || j.State != "running" {
		http.Error(w, "this endpoint is not running", http.StatusConflict)
		return
	}
	if !endpointPath.MatchString(path) {
		http.Error(w, "unsupported path", http.StatusBadRequest)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxAsk))
	if err != nil {
		http.Error(w, "the request is larger than 1 MB", http.StatusRequestEntityTooLarge)
		return
	}
	queue := s.relay.queue(job)
	a := Ask{ID: s.relay.last.Add(1), Method: r.Method, Path: "/" + path, Body: body, Stream: wantsStream(body)}
	answer := make(chan Answer, 1)
	var stream chan streamed
	if a.Stream {
		stream = make(chan streamed, 1)
	}
	s.relay.mu.Lock()
	s.relay.waiting[a.ID] = pending{job, answer, stream}
	s.relay.mu.Unlock()
	defer func() {
		s.relay.mu.Lock()
		delete(s.relay.waiting, a.ID)
		s.relay.mu.Unlock()
		select {
		case got := <-stream:
			close(got.done)
		default:
		}
	}()
	ctx, stop := context.WithTimeout(r.Context(), askWait)
	defer stop()
	select {
	case queue <- a:
	default:
		http.Error(w, "the endpoint is busy", http.StatusTooManyRequests)
		return
	}
	select {
	case got := <-stream:
		pass(w, got)
	case got := <-answer:
		// The model's output is untrusted: never let a browser render it.
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", "attachment")
		w.WriteHeader(got.Status)
		_, _ = w.Write(got.Body)
	case <-ctx.Done():
		http.Error(w, "the endpoint did not answer in time", http.StatusGatewayTimeout)
	}
}

// next hands the machine the next request, waiting a little for one.
func (s *Server) next(w http.ResponseWriter, r *http.Request, node int64) {
	job, err := s.Sched.LeaseJob(r.Context(), pathID(r), node)
	if err != nil {
		fail(w, err)
		return
	}
	select {
	case a := <-s.relay.queue(job):
		reply(w, a)
	case <-time.After(pollWait):
		w.WriteHeader(http.StatusNoContent)
	case <-r.Context().Done():
	}
}

// takeReply takes the machine's reply. It is accepted only for a request made to
// the job this machine holds.
func (s *Server) takeReply(w http.ResponseWriter, r *http.Request, node int64) {
	job, err := s.Sched.LeaseJob(r.Context(), pathID(r), node)
	if err != nil {
		fail(w, err)
		return
	}
	var a Answer
	if !decodeMax(w, r, &a, 2*maxAnswer) {
		return
	}
	if a.Status < 200 || a.Status > 599 || len(a.Body) > maxAnswer {
		a = Answer{ID: a.ID, Status: http.StatusBadGateway, Body: []byte(`{"error":"unusable answer from the endpoint"}`)}
	}
	s.relay.mu.Lock()
	p, ok := s.relay.waiting[a.ID]
	delete(s.relay.waiting, a.ID)
	s.relay.mu.Unlock()
	if !ok || p.job != job {
		http.Error(w, "no such request: "+strconv.FormatInt(a.ID, 10), http.StatusNotFound)
		return
	}
	p.answer <- a
}
