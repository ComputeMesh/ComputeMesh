package agent

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"computemesh/internal/ci"
)

// maxExternal is the most one file in the customer's storage may hold: the
// largest a single signed upload allows.
const maxExternal = 5 << 30

// external reports whether a link points at the customer's storage rather than
// at this ComputeMesh server.
func external(link string) bool { return strings.HasPrefix(link, "https://") }

// client returns how to reach a file. A customer's link is fetched only from a
// public address, so it cannot be used to look around this machine's network.
func (a *Agent) client(link string) (*http.Client, string) {
	if !external(link) {
		return HTTP, a.Server + link
	}
	c := ci.Client(link, a.StorageHosts)
	c.Timeout = 0 // large files take as long as the job's time limit allows
	if a.StorageTLS != nil {
		c.Transport.(*http.Transport).TLSClientConfig = a.StorageTLS
	}
	return c, link
}

// quiet removes the address from an error: a signed link is a password.
func quiet(err error) error {
	var e *url.Error
	if errors.As(err, &e) {
		return errors.New(e.Op + " your storage: " + e.Err.Error())
	}
	return err
}
