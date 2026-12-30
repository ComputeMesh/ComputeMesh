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
	errInternal = errors.New("that address is on a private network; allow it with MESH_CI_ALLOW_HOSTS on the server, or MESH_STORAGE_ALLOW_HOSTS on the machine for storage")
)

// Address normalises the address of a self-hosted GitLab.
func Address(s string) (string, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(s), "/"))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", ErrAddress
	}
	return "https://" + strings.ToLower(u.Host), nil
}

// special are ranges no public service uses. The IPv6 ones carry an IPv4 address
// inside, which could be a private one.
var special = func() (list []netip.Prefix) {
	for _, p := range []string{"100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4",
		"::/96", "64:ff9b::/96", "64:ff9b:1::/48", "2001::/32", "2002::/16"} {
		list = append(list, netip.MustParsePrefix(p))
	}
	return list
}()

// Public is false for private, shared and special addresses.
func Public(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !slices.ContainsFunc(special, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// Client calls an address a user chose. It follows no redirects and, unless the
// operator listed the host, connects only to public addresses. The check is made
// on the address actually dialled, so DNS cannot be used to get round it.
func Client(address string, allowed []string) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	if u, err := url.Parse(address); err != nil || !slices.Contains(allowed, strings.ToLower(u.Hostname())) {
		dialer.Control = func(_, hostport string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(hostport)
			if err != nil || !Public(ap.Addr()) {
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
