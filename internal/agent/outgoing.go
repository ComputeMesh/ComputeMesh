package agent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"computemesh/internal/store"
)

// Place is somewhere jobs usually need this machine to connect to.
type Place struct{ Name, URL string }

// Places are tried when the owner checks the network. Jobs can need others too,
// such as a customer's own storage, so this only shows that HTTPS gets out.
var Places = []Place{
	{"Container images (Docker Hub)", "https://registry-1.docker.io/v2/"},
	{"Container images (GitHub)", "https://ghcr.io/v2/"},
	{"AI models (Hugging Face)", "https://huggingface.co/"},
}

// outgoing tries the places. Any answer will do, even a refusal: it got there.
func (a *Agent) outgoing(ctx context.Context) []store.Outgoing {
	found := make([]store.Outgoing, len(a.Places))
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	var tries sync.WaitGroup
	for i, p := range a.Places {
		tries.Go(func() {
			o := store.Outgoing{Name: p.Name}
			defer func() { found[i] = o }()
			req, err := http.NewRequestWithContext(ctx, http.MethodHead, p.URL, nil)
			if err != nil {
				o.Error = "failed"
				return
			}
			o.Host = req.URL.Host
			start := time.Now()
			res, err := client.Do(req)
			if err != nil {
				o.Error = whyNot(err)
				return
			}
			res.Body.Close()
			o.MS = int(time.Since(start).Milliseconds())
		})
	}
	tries.Wait()
	return found
}

// whyNot puts a failed connection into one word the owner is given advice for.
func whyNot(err error) string {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var unknown x509.UnknownAuthorityError
	var slow net.Error
	switch {
	case errors.As(err, &dns):
		return "dns"
	case errors.As(err, &cert), errors.As(err, &unknown):
		return "tls"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	case errors.As(err, &slow) && slow.Timeout(), errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return "blocked"
	}
	return "failed"
}

// listening reads from Linux which ports programs wait on. What listens on the
// machine itself only is left out: it cannot be reached from outside.
func listening(files ...string) []int {
	found := []int{}
	for _, f := range files {
		data, _ := os.ReadFile(f) // #nosec G304 -- fixed names; absent elsewhere
		for line := range strings.Lines(string(data)) {
			if p := listens(line); p > 0 && !slices.Contains(found, p) {
				found = append(found, p)
			}
		}
	}
	slices.Sort(found)
	return found[:min(len(found), 200)]
}

// listens reads one line of /proc/net/tcp: "0: 0100007F:1F90 00000000:0000 0A …".
func listens(line string) int {
	f := strings.Fields(line)
	if len(f) < 4 || f[3] != "0A" {
		return 0
	}
	address, port, _ := strings.Cut(f[1], ":")
	raw, err := hex.DecodeString(address)
	if err != nil || len(raw)%4 != 0 {
		return 0
	}
	for i := 0; i < len(raw); i += 4 { // each group of four is written backwards
		slices.Reverse(raw[i : i+4])
	}
	ip, ok := netip.AddrFromSlice(raw)
	n, err := strconv.ParseUint(port, 16, 16)
	if !ok || err != nil || ip.Unmap().IsLoopback() {
		return 0
	}
	return int(n)
}
