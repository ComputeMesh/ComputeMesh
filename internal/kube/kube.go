// Package kube reaches a rented cluster through the ComputeMesh server. kubectl
// talks TLS to the cluster itself, so the server only carries encrypted bytes.
package kube

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
)

var address = regexp.MustCompile(`https://127\.0\.0\.1:\d+`)

// Point makes an access file use a port on this computer.
func Point(kubeconfig string, port int) string {
	return address.ReplaceAllString(kubeconfig, fmt.Sprintf("https://127.0.0.1:%d", port))
}

// Forward passes every connection made to l on to the cluster of one job, until
// l is closed. report is told why a connection could not be made.
func Forward(ctx context.Context, l net.Listener, server, key string, job int64, report func(error)) error {
	for {
		local, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return nil
		} else if err != nil {
			return err
		}
		go func() {
			defer local.Close()
			remote, err := Connect(ctx, server, key, job)
			if err != nil {
				report(err)
				return
			}
			defer remote.Close()
			go func() {
				_, _ = io.Copy(remote, local)
				remote.Close()
			}()
			_, _ = io.Copy(local, remote)
		}()
	}
}

// Connect opens one connection to the job's cluster.
func Connect(ctx context.Context, server, key string, job int64) (io.ReadWriteCloser, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/v1/jobs/%d/connect", strings.TrimRight(server, "/"), job), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "mesh-tunnel")
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	conn, ok := res.Body.(io.ReadWriteCloser)
	if res.StatusCode != http.StatusSwitchingProtocols || !ok {
		text, _ := io.ReadAll(io.LimitReader(res.Body, 500))
		res.Body.Close()
		return nil, fmt.Errorf("%s: %s", res.Status, strings.TrimSpace(string(text)))
	}
	return conn, nil
}
