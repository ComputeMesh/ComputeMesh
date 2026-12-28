// Package keycloak manages companies and their people in the sign-in service,
// through its admin interface. A company is a group under /companies.
package keycloak

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

var (
	ErrExists   = errors.New("that company or email address is already registered")
	ErrNotFound = errors.New("no such company or person")
)

// Member is one person in a company.
type Member struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	First    string `json:"first_name"`
	Last     string `json:"last_name"`
	Email    string `json:"email"`
	Enabled  bool   `json:"enabled"`
	Admin    bool   `json:"admin"`
	Consumer bool   `json:"consumer"`
	Provider bool   `json:"provider"`
	Pending  bool   `json:"pending"` // has not chosen a password yet
}

// Client signs in as a service account that may manage users of one realm.
type Client struct {
	issuer, admin, id, secret string
	http                      *http.Client
}

// New takes the realm's issuer address, such as https://host/realms/name.
func New(issuer, id, secret string) *Client {
	return &Client{issuer: issuer, admin: strings.Replace(issuer, "/realms/", "/admin/realms/", 1),
		id: id, secret: secret, http: &http.Client{Timeout: 15 * time.Second}}
}

func (c *Client) token(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", c.issuer+"/protocol/openid-connect/token",
		strings.NewReader(url.Values{"grant_type": {"client_credentials"}, "client_id": {c.id}, "client_secret": {c.secret}}.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("cannot reach the sign-in service: %w", err)
	}
	defer res.Body.Close()
	var out struct {
		Token string `json:"access_token"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&out) != nil || out.Token == "" {
		return "", errors.New("the sign-in service refused the server's account")
	}
	return out.Token, nil
}

// call returns the Location header of what was created, if any.
func (c *Client) call(ctx context.Context, method, path string, in, out any) (string, error) {
	token, err := c.token(ctx)
	if err != nil {
		return "", err
	}
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return "", err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.admin+path, body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusConflict:
		return "", ErrExists
	case res.StatusCode == http.StatusNotFound:
		return "", ErrNotFound
	case res.StatusCode >= 300:
		return "", fmt.Errorf("sign-in service: %s %s: %s", method, path, res.Status)
	}
	if out != nil {
		err = json.NewDecoder(res.Body).Decode(out)
	}
	return res.Header.Get("Location"), err
}

type group struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (c *Client) parent(ctx context.Context) (string, error) {
	var g group
	_, err := c.call(ctx, "GET", "/group-by-path/companies", nil, &g)
	return g.ID, err
}

func (c *Client) company(ctx context.Context, name string) (string, error) {
	var g group
	_, err := c.call(ctx, "GET", "/group-by-path/companies/"+url.PathEscape(name), nil, &g)
	return g.ID, err
}

// Companies lists the names of all companies.
func (c *Client) Companies(ctx context.Context) ([]string, error) {
	parent, err := c.parent(ctx)
	if err != nil {
		return nil, err
	}
	var groups []group
	if _, err := c.call(ctx, "GET", "/groups/"+parent+"/children?max=1000", nil, &groups); err != nil {
		return nil, err
	}
	names := []string{}
	for _, g := range groups {
		names = append(names, g.Name)
	}
	slices.Sort(names)
	return names, nil
}

func (c *Client) CreateCompany(ctx context.Context, name string) error {
	parent, err := c.parent(ctx)
	if err == nil {
		_, err = c.call(ctx, "POST", "/groups/"+parent+"/children", map[string]string{"name": name}, nil)
	}
	return err
}

var roleNames = []string{"company-admin", "consumer", "provider"}

// Members lists the people of one company, with their roles.
func (c *Client) Members(ctx context.Context, company string) ([]Member, error) {
	id, err := c.company(ctx, company)
	if err != nil {
		return nil, err
	}
	var users []struct {
		ID, Username, FirstName, LastName, Email string
		Enabled                                  bool
		RequiredActions                          []string
	}
	if _, err := c.call(ctx, "GET", "/groups/"+id+"/members?max=500&briefRepresentation=false", nil, &users); err != nil {
		return nil, err
	}
	list := []Member{}
	for _, u := range users {
		var roles []group
		if _, err := c.call(ctx, "GET", "/users/"+u.ID+"/role-mappings/realm", nil, &roles); err != nil {
			return nil, err
		}
		has := func(name string) bool {
			return slices.ContainsFunc(roles, func(r group) bool { return r.Name == name })
		}
		list = append(list, Member{ID: u.ID, Username: u.Username, First: u.FirstName, Last: u.LastName, Email: u.Email,
			Enabled: u.Enabled, Pending: slices.Contains(u.RequiredActions, "UPDATE_PASSWORD"), Admin: has("company-admin"), Consumer: has("consumer"), Provider: has("provider")})
	}
	return list, nil
}

func (c *Client) setRoles(ctx context.Context, user string, m Member) error {
	want := map[string]bool{"company-admin": m.Admin, "consumer": m.Consumer, "provider": m.Provider}
	for _, name := range roleNames {
		var role map[string]any
		if _, err := c.call(ctx, "GET", "/roles/"+name, nil, &role); err != nil {
			return err
		}
		method := "DELETE"
		if want[name] {
			method = "POST"
		}
		if _, err := c.call(ctx, method, "/users/"+user+"/role-mappings/realm", []any{role}, nil); err != nil {
			return err
		}
	}
	return nil
}

// Add creates a person in a company and returns a password that works once:
// they choose their own when they first sign in.
func (c *Client) Add(ctx context.Context, company string, m Member) (string, error) {
	if _, err := c.company(ctx, company); err != nil {
		return "", err
	}
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	password := base64.RawURLEncoding.EncodeToString(raw)
	location, err := c.call(ctx, "POST", "/users", map[string]any{
		"username": strings.ToLower(m.Email), "email": m.Email, "firstName": m.First, "lastName": m.Last,
		"enabled": true, "groups": []string{"/companies/" + company}, "requiredActions": []string{"UPDATE_PASSWORD"},
		"attributes":  map[string]any{"company": []string{company}}, // named in the invitation
		"credentials": []any{map[string]any{"type": "password", "value": password, "temporary": true}},
	}, nil)
	if err != nil {
		return "", err
	}
	id := location[strings.LastIndexByte(location, '/')+1:]
	if err := c.setRoles(ctx, id, m); err != nil {
		// Half an account would be a surprise later.
		_, _ = c.call(ctx, "DELETE", "/users/"+id, nil, nil)
		return "", err
	}
	return password, nil
}

// Invite emails a person a link to choose their password. The link works once,
// for three days, and leads back to the given address.
func (c *Client) Invite(ctx context.Context, email, back string) error {
	var users []struct{ ID string }
	q := url.Values{"exact": {"true"}, "email": {email}}
	if _, err := c.call(ctx, "GET", "/users?"+q.Encode(), nil, &users); err != nil {
		return err
	}
	if len(users) != 1 {
		return ErrNotFound
	}
	link := url.Values{"client_id": {"computemesh-web"}, "redirect_uri": {back}, "lifespan": {"259200"}}
	_, err := c.call(ctx, "PUT", "/users/"+url.PathEscape(users[0].ID)+"/execute-actions-email?"+link.Encode(), []string{"UPDATE_PASSWORD"}, nil)
	return err
}

// Update changes a person's roles and whether they may sign in.
func (c *Client) Update(ctx context.Context, m Member) error {
	if _, err := c.call(ctx, "PUT", "/users/"+url.PathEscape(m.ID), map[string]any{"enabled": m.Enabled}, nil); err != nil {
		return err
	}
	if !m.Enabled {
		if _, err := c.call(ctx, "POST", "/users/"+url.PathEscape(m.ID)+"/logout", nil, nil); err != nil {
			return err
		}
	}
	return c.setRoles(ctx, url.PathEscape(m.ID), m)
}
