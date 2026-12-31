package keycloak

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

type user struct {
	ID, Username, FirstName, LastName, Email string
	Enabled                                  bool
	Groups, RequiredActions                  []string
	Credentials                              []struct{ Value string }
	roles                                    []string
}

// service stands in for Keycloak: just the part of its interface that is used.
type service struct {
	groups  []string
	users   map[string]*user
	mailed  []string
	noRoles bool // refuses to give roles
	out     []string
}

func (k *service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	say := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	if strings.HasSuffix(r.URL.Path, "/protocol/openid-connect/token") {
		if r.FormValue("client_secret") != "secret" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		say(map[string]string{"access_token": "T"})
		return
	}
	if r.Header.Get("Authorization") != "Bearer T" {
		http.Error(w, "no", http.StatusUnauthorized)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/admin/realms/mesh")
	part := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case path == "/group-by-path/companies":
		say(group{ID: "top"})
	case strings.HasPrefix(path, "/group-by-path/companies/"):
		if !slices.Contains(k.groups, part[2]) {
			http.NotFound(w, r)
			return
		}
		say(group{ID: "g-" + part[2], Name: part[2]})
	case path == "/groups/top/children" && r.Method == "GET":
		list := []group{}
		for _, g := range k.groups {
			list = append(list, group{Name: g})
		}
		say(list)
	case path == "/groups/top/children":
		var g group
		_ = json.NewDecoder(r.Body).Decode(&g)
		if slices.Contains(k.groups, g.Name) {
			w.WriteHeader(http.StatusConflict)
			return
		}
		k.groups = append(k.groups, g.Name)
	case part[0] == "groups" && part[2] == "members":
		list := []*user{}
		for _, u := range k.users {
			if slices.Contains(u.Groups, "/companies/"+strings.TrimPrefix(part[1], "g-")) {
				list = append(list, u)
			}
		}
		say(list)
	case part[0] == "roles":
		say(map[string]string{"id": part[1], "name": part[1]})
	case path == "/users" && r.Method == "GET":
		list := []*user{}
		for _, u := range k.users {
			if u.Email == r.FormValue("email") {
				list = append(list, u)
			}
		}
		say(list)
	case path == "/users":
		u := &user{}
		_ = json.NewDecoder(r.Body).Decode(u)
		u.ID = "u-" + u.Username
		if k.users[u.ID] != nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		k.users[u.ID] = u
		w.Header().Set("Location", "http://"+r.Host+"/admin/realms/mesh/users/"+u.ID)
		w.WriteHeader(http.StatusCreated)
	case part[0] == "users" && k.users[part[1]] == nil:
		http.NotFound(w, r)
	case part[0] == "users" && len(part) == 2 && r.Method == "DELETE":
		delete(k.users, part[1])
	case part[0] == "users" && len(part) == 2:
		_ = json.NewDecoder(r.Body).Decode(k.users[part[1]])
	case part[0] == "users" && part[2] == "logout":
		k.out = append(k.out, part[1])
	case part[0] == "users" && part[2] == "execute-actions-email":
		k.mailed = append(k.mailed, part[1]+" "+r.FormValue("redirect_uri"))
	case part[0] == "users" && r.Method == "GET":
		list := []group{}
		for _, name := range k.users[part[1]].roles {
			list = append(list, group{Name: name})
		}
		say(list)
	case part[0] == "users" && k.noRoles:
		w.WriteHeader(http.StatusInternalServerError)
	case part[0] == "users":
		var roles []group
		_ = json.NewDecoder(r.Body).Decode(&roles)
		u := k.users[part[1]]
		u.roles = slices.DeleteFunc(u.roles, func(n string) bool { return n == roles[0].Name })
		if r.Method == "POST" {
			u.roles = append(u.roles, roles[0].Name)
		}
	default:
		http.NotFound(w, r)
	}
}

func TestPeople(t *testing.T) {
	ctx := context.Background()
	fake := &service{users: map[string]*user{}}
	web := httptest.NewServer(fake)
	defer web.Close()
	c := New(web.URL+"/realms/mesh", "server", "secret")
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ok(c.CreateCompany(ctx, "labs"))
	ok(c.CreateCompany(ctx, "atlas"))
	if err := c.CreateCompany(ctx, "labs"); !errors.Is(err, ErrExists) {
		t.Fatal("a company was made twice: ", err)
	}
	if names, err := c.Companies(ctx); err != nil || !slices.Equal(names, []string{"atlas", "labs"}) {
		t.Fatal("companies: ", names, err)
	}

	password, err := c.Add(ctx, "labs", Member{First: "Ann", Last: "Lee", Email: "Ann@labs.test", Admin: true, Consumer: true})
	ok(err)
	ann := fake.users["u-ann@labs.test"]
	if ann == nil || len(password) < 16 || ann.Credentials[0].Value != password {
		t.Fatal("no password that works: ", ann)
	}
	list, err := c.Members(ctx, "labs")
	ok(err)
	if len(list) != 1 || !list[0].Admin || !list[0].Consumer || list[0].Provider || !list[0].Pending || !list[0].Enabled {
		t.Fatalf("members: %+v", list)
	}
	if others, err := c.Members(ctx, "atlas"); err != nil || len(others) != 0 {
		t.Fatal("somebody is in the wrong company: ", others, err)
	}
	if _, err := c.Add(ctx, "atlas", Member{Email: "ann@labs.test"}); !errors.Is(err, ErrExists) {
		t.Fatal("one address in two companies: ", err)
	}
	if _, err := c.Add(ctx, "nobody", Member{Email: "x@nobody.test"}); !errors.Is(err, ErrNotFound) {
		t.Fatal("added to a company that is not there: ", err)
	}
	// Whoever gets no roles gets no account either.
	fake.noRoles = true
	if _, err := c.Add(ctx, "labs", Member{Email: "half@labs.test"}); err == nil || fake.users["u-half@labs.test"] != nil {
		t.Fatal("half an account was left: ", err)
	}
	fake.noRoles = false

	ok(c.Invite(ctx, "Ann@labs.test", "https://mesh.test/"))
	if err := c.Invite(ctx, "nobody@labs.test", ""); !errors.Is(err, ErrNotFound) {
		t.Fatal("invited somebody unknown: ", err)
	}
	if !slices.Equal(fake.mailed, []string{ann.ID + " https://mesh.test/"}) {
		t.Fatal("invitations: ", fake.mailed)
	}

	m := list[0]
	m.Admin, m.Provider = false, true
	ok(c.Update(ctx, m))
	if len(fake.out) != 0 || !slices.Contains(ann.roles, "provider") || slices.Contains(ann.roles, "company-admin") {
		t.Fatal("roles were not changed: ", ann.roles)
	}
	m.Enabled = false
	ok(c.Update(ctx, m))
	if ann.Enabled || !slices.Equal(fake.out, []string{ann.ID}) {
		t.Fatal("a removed person is still signed in")
	}

	if _, err := New(web.URL+"/realms/mesh", "server", "wrong").Companies(ctx); err == nil || strings.Contains(err.Error(), "wrong") {
		t.Fatal("a wrong password: ", err)
	}
}
