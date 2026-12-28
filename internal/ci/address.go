package ci

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"
)

var (
	ErrAddress  = errors.New("give your GitLab address as https://host, for example https://gitlab.example.com")
	errInternal = errors.New("that address is on a private network; the operator must allow it in MESH_CI_ALLOW_HOSTS")
)

// Address normalises the address of a self-hosted GitLab.
func Address(s string) (string, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(s), "/"))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", ErrAddress
	}
	return "https://" + strings.ToLower(u.Host), nil
}

var carrierNAT = netip.MustParsePrefix("100.64.0.0/10")

func public(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !carrierNAT.Contains(ip)
}

// Client calls an address a user chose. It follows no redirects and, unless the
// operator listed the host, connects only to public addresses. The check is made
// on the address actually dialled, so DNS cannot be used to get round it.
func Client(address string, allowed []string) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	if u, err := url.Parse(address); err != nil || !slices.Contains(allowed, strings.ToLower(u.Hostname())) {
		dialer.Control = func(_, hostport string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(hostport)
			if err != nil || !public(ap.Addr()) {
				return errInternal
			}
			return nil
		}
	}
	return &http.Client{
		Timeout:       30 * time.Second,
		Transport:     &http.Transport{DialContext: dialer.DialContext, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
