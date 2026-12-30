// Package mail sends messages through an SMTP server, as plain text and laid out.
package mail

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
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
	if s.from.Name == "" {
		s.from.Name = "ComputeMesh" // else inboxes show only the address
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
	// Plain text for those who prefer it, and the same words laid out, with the
	// logo inside the message so that nothing is loaded from anywhere.
	var words, all bytes.Buffer
	alternatives := multipart.NewWriter(&words)
	for _, p := range []struct{ kind, text string }{{"plain", body}, {"html", page(subject, body)}} {
		part, err := alternatives.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {"text/" + p.kind + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return err
		}
		q := quotedprintable.NewWriter(part)
		if _, err := q.Write([]byte(p.text)); err != nil {
			return err
		}
		if err := q.Close(); err != nil {
			return err
		}
	}
	related := multipart.NewWriter(&all)
	text, err1 := related.CreatePart(textproto.MIMEHeader{"Content-Type": {"multipart/alternative; boundary=" + alternatives.Boundary()}})
	if err := errors.Join(alternatives.Close(), err1); err != nil {
		return err
	}
	if _, err := words.WriteTo(text); err != nil {
		return err
	}
	image, err := related.CreatePart(textproto.MIMEHeader{"Content-Type": {"image/png"}, "Content-Transfer-Encoding": {"base64"},
		"Content-Id": {"<logo>"}, "Content-Disposition": {`inline; filename="logo.png"`}})
	if err != nil {
		return err
	}
	for coded := base64.StdEncoding.EncodeToString(logo); coded != ""; {
		n := min(76, len(coded))
		if _, err := io.WriteString(image, coded[:n]+"\r\n"); err != nil {
			return err
		}
		coded = coded[n:]
	}
	if err := related.Close(); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: multipart/related; type=\"multipart/alternative\"; boundary=%s\r\nAuto-Submitted: auto-generated\r\n\r\n%s",
		s.from, rcpt, mime.QEncoding.Encode("utf-8", subject), time.Now().Format(time.RFC1123Z), related.Boundary(), all.String()); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
