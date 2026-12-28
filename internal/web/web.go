// Package web serves the dashboard.
package web

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed static
var files embed.FS

// Handler serves the dashboard. signOn is the only other origin it may contact,
// besides Cloudflare's captcha when one is set up.
func Handler(signOn string, captcha bool) http.Handler {
	extra := ""
	if captcha {
		const from = " https://challenges.cloudflare.com"
		extra = "; script-src 'self'" + from + "; frame-src" + from
	}
	static, err := fs.Sub(files, "static")
	if err != nil {
		panic(err)
	}
	h := http.FileServerFS(static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self' "+signOn+"; frame-ancestors 'none'"+extra)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		h.ServeHTTP(w, r)
	})
}
