// Package mail sends plain text messages through an SMTP server.
package mail

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"html"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"net/smtp"
	"net/textproto"
	"net/url"
	"strings"
	"time"
)

type Sender struct {
	host, port, user, password string
	implicit                   bool // TLS from the first byte
	from                       *netmail.Address
}

// New reads an address such as smtp://user:password@mail.example.com:587, or
// smtps://... for a server that expects TLS at once.
func New(address, from string) (*Sender, error) {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || (u.Scheme != "smtp" && u.Scheme != "smtps") {
		// The address holds a password, so it is not repeated.
		return nil, errors.New("the mail server address must look like smtp://user:password@host:587")
	}
	s := &Sender{host: u.Hostname(), port: u.Port(), implicit: u.Scheme == "smtps"}
	if s.port == "" {
		s.port = map[bool]string{false: "587", true: "465"}[s.implicit]
	}
	if u.User != nil {
		s.user = u.User.Username()
		s.password, _ = u.User.Password()
	}
	if s.from, err = netmail.ParseAddress(from); err != nil {
		return nil, fmt.Errorf("the sender address: %w", err)
	}
	return s, nil
}

// Send delivers one message. Anything but a server on this computer must use
// TLS, so neither the password nor the message travels in the clear.
func (s *Sender) Send(ctx context.Context, to, subject, body string) error {
	rcpt, err := netmail.ParseAddress(to)
	if err != nil || rcpt.Address != to {
		return errors.New("bad recipient address")
	}
	ctx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(s.host, s.port))
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	conn.SetDeadline(deadline)
	secure := &tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}
	if s.implicit {
		conn = tls.Client(conn, secure)
	}
	c, err := smtp.NewClient(conn, s.host)
	if err != nil {
		return err
	}
	defer c.Close()
	ip := net.ParseIP(s.host)
	local := s.host == "localhost" || ip != nil && ip.IsLoopback()
	if ok, _ := c.Extension("STARTTLS"); ok && !s.implicit {
		if err := c.StartTLS(secure); err != nil {
			return err
		}
	} else if !s.implicit && !local {
		return errors.New("the mail server offers no encryption")
	}
	if s.user != "" {
		if err := c.Auth(smtp.PlainAuth("", s.user, s.password, s.host)); err != nil {
			return err
		}
	}
	if err := c.Mail(s.from.Address); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	// A line break in a header would let text add headers of its own.
	subject = strings.NewReplacer("\r", " ", "\n", " ").Replace(subject)
	// Plain text for those who prefer it, and the same words laid out.
	var parts bytes.Buffer
	mp := multipart.NewWriter(&parts)
	for _, p := range []struct{ kind, text string }{{"plain", body}, {"html", page(subject, body)}} {
		part, err := mp.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {"text/" + p.kind + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return err
		}
		q := quotedprintable.NewWriter(part)
		q.Write([]byte(p.text))
		if err := q.Close(); err != nil {
			return err
		}
	}
	if err := mp.Close(); err != nil {
		return err
	}
	fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=%s\r\nAuto-Submitted: auto-generated\r\n\r\n%s",
		s.from, rcpt, mime.QEncoding.Encode("utf-8", subject), time.Now().Format(time.RFC1123Z), mp.Boundary(), parts.String())
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// page lays a message out. All of it is escaped: names in it come from users.
// A line "Sign in: https://..." becomes a button.
func page(subject, body string) string {
	var text strings.Builder
	for _, block := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n\n") {
		if link, ok := strings.CutPrefix(block, "Sign in: "); ok && (strings.HasPrefix(link, "https://") || strings.HasPrefix(link, "http://")) && !strings.ContainsAny(link, " \n") {
			fmt.Fprintf(&text, `<p style="margin:24px 0 0"><a href="%s" style="display:inline-block;background:#1d4ed8;border-radius:8px;padding:12px 26px;color:#ffffff;font-weight:600;text-decoration:none">Open ComputeMesh</a></p>`, html.EscapeString(link))
			continue
		}
		fmt.Fprintf(&text, `<p style="margin:0 0 14px;font-size:15px;line-height:1.6">%s</p>`, strings.ReplaceAll(html.EscapeString(block), "\n", "<br>"))
	}
	return `<!doctype html><html lang="en"><body style="margin:0;padding:0;background:#f4f5f7;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#16202e">` +
		`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#f4f5f7"><tr><td align="center" style="padding:32px 16px">` +
		`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:560px;background:#ffffff;border:1px solid #e4e7ec;border-radius:12px;overflow:hidden;text-align:left">` +
		`<tr><td style="background:#121826;padding:20px 32px;color:#ffffff;font-size:18px;font-weight:700">ComputeMesh</td></tr><tr><td style="padding:32px">` +
		`<h1 style="margin:0 0 16px;font-size:20px;line-height:1.35">` + html.EscapeString(subject) + `</h1>` + text.String() +
		`</td></tr></table></td></tr></table></body></html>`
}
