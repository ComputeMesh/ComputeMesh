package api

import (
	"context"
	"errors"
	"slices"
	"strings"

	"computemesh/internal/store"

	"github.com/coreos/go-oidc/v3/oidc"
)

const audience = "computemesh-api"

// SSO accepts access tokens from one Keycloak realm.
type SSO struct {
	Issuer   string
	Client   string // public client used by the dashboard
	verifier *oidc.IDTokenVerifier
}

// NewSSO fetches signing keys lazily, so the API starts even if Keycloak is down.
func NewSSO(issuer, client string) *SSO {
	keys := oidc.NewRemoteKeySet(context.Background(), issuer+"/protocol/openid-connect/certs")
	return &SSO{Issuer: issuer, Client: client,
		verifier: oidc.NewVerifier(issuer, keys, &oidc.Config{ClientID: audience})}
}

type claims struct {
	Subject  string `json:"sub"`
	Username string `json:"preferred_username"`
	FullName string `json:"name"`
	Email    string `json:"email"`
	Groups   []string
	Access   struct {
		Roles []string `json:"roles"`
	} `json:"realm_access"`
}

// identity maps a token to the account that owns jobs and machines:
// the company if the user is in one, otherwise the user alone.
func identity(c claims) (external, account string, consumer, provider bool) {
	external, account = "user:"+c.Subject, c.Username
	groups := slices.Clone(c.Groups)
	slices.Sort(groups)
	for _, g := range groups {
		if name, ok := strings.CutPrefix(g, "/companies/"); ok && name != "" && !strings.Contains(name, "/") {
			external, account = "company:"+name, name
			break
		}
	}
	return external, account, slices.Contains(c.Access.Roles, "consumer"), slices.Contains(c.Access.Roles, "provider")
}

func (s *Server) ssoUser(ctx context.Context, raw string) (store.User, error) {
	token, err := s.SSO.verifier.Verify(ctx, raw)
	if err != nil {
		return store.User{}, store.ErrNotFound
	}
	var c claims
	if err := token.Claims(&c); err != nil || c.Subject == "" {
		return store.User{}, errors.New("token has no subject")
	}
	if off, err := s.Sched.Blocked(ctx, c.Subject); err != nil {
		return store.User{}, err
	} else if off {
		return store.User{}, store.ErrNotFound
	}
	// The platform's own staff, if the sign-in service gives them the role.
	if slices.Contains(c.Access.Roles, "platform-admin") {
		return store.User{Name: c.Username, FullName: c.FullName, Email: c.Email, Consumer: true, Provider: true}, nil
	}
	external, account, consumer, provider := identity(c)
	id, err := s.Sched.SSOAccount(ctx, external, account)
	if err != nil {
		return store.User{}, err
	}
	company := strings.HasPrefix(external, "company:")
	// Someone with no role at all has been blocked by the operator and stays so.
	if !company && (consumer || provider) {
		if consumer, provider, err = s.Sched.ChosenRoles(ctx, id, consumer, provider); err != nil {
			return store.User{}, err
		}
	}
	admin := company && slices.Contains(c.Access.Roles, "company-admin")
	if company {
		// Rights an admin has just removed stop now, not when the token runs out.
		if admin, consumer, provider, err = s.Sched.Rights(ctx, c.Subject, admin, consumer, provider); err != nil {
			return store.User{}, err
		}
	}
	return store.User{ID: &id, Name: c.Username, FullName: c.FullName, Email: c.Email,
		CompanyAdmin: admin,
		Company:      company, Account: account, Consumer: consumer, Provider: provider}, nil
}
