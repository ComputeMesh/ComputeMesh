package agent

import (
	"log"
	"net"
	"time"

	"computemesh/internal/api"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
)

// relay runs inside the job's container and joins its stdin and stdout to the
// app listening there.
const relay = `import os,socket,sys,threading
s=socket.create_connection(("127.0.0.1",int(sys.argv[1])))
def up():
    while True:
        d=os.read(0,65536)
        if not d: break
        s.sendall(d)
    s.shutdown(socket.SHUT_WR)
threading.Thread(target=up,daemon=True).start()
while True:
    d=s.recv(65536)
    if not d: break
    while d: d=d[os.write(1,d):]
os._exit(0)`

// tunnel carries one connection between the server and the app in the job.
func (a *Agent) tunnel(ctx context.Context, box execer, lease int64, name string, port int, id int64) error {
	conn, err := a.upgrade(ctx, lease, id)
	if err != nil {
		return err
	}
	defer conn.Close()
	// A real pipe, so the command can end while the server is still silent.
	in, out, err := os.Pipe()
	if err != nil {
		return err
	}
	defer in.Close()
	go func() {
		_, _ = io.Copy(out, conn)
		out.Close()
	}()
	return box.Exec(ctx, name, in, conn, "python", "-c", relay, strconv.Itoa(port))
}

// upgrade opens the connection the server asked for.
func (a *Agent) upgrade(ctx context.Context, lease, id int64) (io.ReadWriteCloser, error) {
	client, full := a.client(fmt.Sprintf("/v1/leases/%d/tunnel/%d", lease, id))
	req, err := http.NewRequestWithContext(ctx, "POST", full, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+a.Token)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "mesh-tunnel")
	// No time limit: a notebook's live connection stays open as long as it is used.
	res, err := (&http.Client{Transport: client.Transport}).Do(req)
	if err != nil {
		return nil, quiet(err)
	}
	conn, ok := res.Body.(io.ReadWriteCloser)
	if res.StatusCode != http.StatusSwitchingProtocols || !ok {
		res.Body.Close()
		return nil, fmt.Errorf("tunnel refused: %s", res.Status)
	}
	return conn, nil
}

// reachCluster passes connections to a rented cluster's API until ctx ends. The
// cluster's port is only open on this computer.
func (a *Agent) reachCluster(ctx context.Context, lease int64, address string) {
	for ctx.Err() == nil {
		var ask api.Ask
		status, err := a.post(ctx, fmt.Sprintf("/v1/leases/%d/next", lease), struct{}{}, &ask)
		if err != nil {
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
			continue
		}
		if status != http.StatusOK || ask.Method != api.TunnelMethod {
			continue
		}
		go func() {
			local, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
			if err != nil {
				log.Print("cluster: ", err)
				return
			}
			defer local.Close()
			conn, err := a.upgrade(ctx, lease, ask.ID)
			if err != nil {
				log.Print("cluster: ", err)
				return
			}
			defer conn.Close()
			defer context.AfterFunc(ctx, func() { conn.Close() })()
			go func() {
				_, _ = io.Copy(local, conn)
				local.Close()
			}()
			_, _ = io.Copy(conn, local)
		}()
	}
}
