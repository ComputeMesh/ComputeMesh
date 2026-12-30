package test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	embedded "github.com/fergusstrange/embedded-postgres"

	"computemesh/internal/api"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"
)

// One command adds as many machines as its owner chose, and no more, also when
// they all come at once.
func TestOneCommandAddsSeveralMachines(t *testing.T) {
	ctx := t.Context()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54374).RuntimePath(filepath.Join(t.TempDir(), "pg")))
	must(t, pg.Start())
	defer pg.Stop()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54374/postgres", 30*time.Second)
	must(t, err)
	srv := httptest.NewServer((&api.Server{Sched: scheduler.Scheduler{Store: st}, AdminKey: "k", Secret: make([]byte, 32)}).Handler())
	defer srv.Close()
	call := func(path, body string) (int, string) {
		req, err := http.NewRequest("POST", srv.URL+path, strings.NewReader(body))
		must(t, err)
		req.Header.Set("Authorization", "Bearer k")
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		defer res.Body.Close()
		out, err := io.ReadAll(res.Body)
		must(t, err)
		return res.StatusCode, string(out)
	}
	for _, bad := range []int{0, -1, 51} {
		if code, _ := call("/v1/enroll-tokens", fmt.Sprintf(`{"count":%d}`, bad)); code != 400 {
			t.Fatal(bad, " machines: ", code)
		}
	}
	for body, want := range map[string]int32{"": 1, `{"count":3}`: 3} {
		code, out := call("/v1/enroll-tokens", body)
		var made struct{ Token string }
		if code != 200 || json.Unmarshal([]byte(out), &made) != nil {
			t.Fatal(code, out)
		}
		var added atomic.Int32
		var all sync.WaitGroup
		for i := range 8 {
			all.Go(func() {
				in, _ := json.Marshal(api.EnrollRequest{Token: made.Token, Node: store.Node{Owner: fmt.Sprint("server-", i), Arch: "amd64", CPU: 4, MemMB: 4096, DiskMB: 4096}})
				if code, _ := call("/v1/nodes/enroll", string(in)); code == 200 {
					added.Add(1)
				}
			})
		}
		all.Wait()
		if added.Load() != want {
			t.Errorf("%q added %d machines, want %d", body, added.Load(), want)
		}
	}
	// Each of them has its network checked once without being asked.
	list, err := st.Nodes(ctx, store.User{})
	must(t, err)
	for _, n := range list {
		port, err := st.ReachAsked(ctx, n.ID)
		must(t, err)
		if port != 22001 || !n.ReachAsked {
			t.Errorf("machine %d is not checked: port %d", n.ID, port)
		}
	}
}
