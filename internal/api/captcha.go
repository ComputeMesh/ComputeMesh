package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Turnstile is Cloudflare's captcha. It guards the one form anyone can send.
type Turnstile struct {
	SiteKey, Secret string
	Verify          string // empty for Cloudflare's address; tests set their own
}

// passed asks Cloudflare whether this answer is genuine. Anything unclear,
// including Cloudflare being unreachable, counts as no.
func (t *Turnstile) passed(ctx context.Context, answer, address string) bool {
	if answer == "" || len(answer) > 2048 {
		return false
	}
	to := t.Verify
	if to == "" {
		to = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
	}
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	form := url.Values{"secret": {t.Secret}, "response": {answer}, "remoteip": {address}}
	req, err := http.NewRequestWithContext(ctx, "POST", to, strings.NewReader(form.Encode()))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var out struct {
		Success bool `json:"success"`
	}
	return res.StatusCode == http.StatusOK && json.NewDecoder(res.Body).Decode(&out) == nil && out.Success
}
