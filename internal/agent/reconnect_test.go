package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRetry(t *testing.T) {
	defer func(w []time.Duration) { retryWaits = w }(retryWaits)
	retryWaits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	for _, c := range []struct {
		name  string
		codes []int // answers in order
		calls int
		fails bool
	}{
		{"a server error passes", []int{502, 503, 200}, 3, false},
		{"a refusal is final", []int{409}, 1, true},
		{"it gives up", []int{500, 500, 500, 500}, 4, true},
	} {
		calls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.codes[calls])
			calls++
		}))
		a := &Agent{Server: srv.URL}
		err := retry(context.Background(), func() (int, error) { return a.post(context.Background(), "/", nil, nil) })
		srv.Close()
		if calls != c.calls || (err != nil) != c.fails {
			t.Errorf("%s: %d calls, error %v", c.name, calls, err)
		}
	}
}

func TestComesBackOnline(t *testing.T) {
	down := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if down {
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer srv.Close()
	a := &Agent{Server: srv.URL}
	if a.heartbeat(context.Background()) != errOffline || !a.offline.Load() {
		t.Fatal("should be offline")
	}
	down = false
	if a.heartbeat(context.Background()) != nil || a.offline.Load() {
		t.Fatal("should be online again")
	}
}
