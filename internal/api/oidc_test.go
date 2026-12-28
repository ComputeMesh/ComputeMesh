package api

import "testing"

func TestIdentity(t *testing.T) {
	c := claims{Subject: "1", Username: "alice", Groups: []string{"/companies/acme"}}
	c.Access.Roles = []string{"consumer"}
	ext, name, consumer, provider := identity(c)
	if ext != "company:acme" || name != "acme" || !consumer || provider {
		t.Fatal(ext, name, consumer, provider)
	}
	// A group that merely looks similar must not join a company.
	c.Groups = []string{"/other/companies/acme", "/companies/acme/sub"}
	if ext, _, _, _ := identity(c); ext != "user:1" {
		t.Fatal(ext)
	}
}
