package mail

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
)

// server accepts one message and returns everything the client said.
func server(t *testing.T) (string, <-chan string) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	got := make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		var all strings.Builder
		r, data := bufio.NewReader(c), false
		c.Write([]byte("220 test\r\n"))
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				break
			}
			all.WriteString(line)
			switch {
			case data && line == ".\r\n":
				data = false
				c.Write([]byte("250 ok\r\n"))
			case data:
			case strings.HasPrefix(line, "DATA"):
				data = true
				c.Write([]byte("354 go\r\n"))
			case strings.HasPrefix(line, "QUIT"):
				c.Write([]byte("221 bye\r\n"))
				got <- all.String()
				return
			default:
				c.Write([]byte("250 ok\r\n"))
			}
		}
	}()
	return l.Addr().String(), got
}

func TestSend(t *testing.T) {
	addr, got := server(t)
	s, err := New("smtp://"+addr, "ComputeMesh <no-reply@example.com>")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Send(context.Background(), "ann@example.com", "Job done\r\nBcc: x@evil.test", "one\ntwo"); err != nil {
		t.Fatal(err)
	}
	text := <-got
	for _, want := range []string{"RCPT TO:<ann@example.com>", "Subject: Job done  Bcc: x@evil.test\r\n", "one\r\ntwo\r\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %q", want, text)
		}
	}
	for _, want := range []string{"multipart/related", "Content-Id: <logo>", "multipart/alternative", "text/plain", "text/html"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
	laid := page("A <b>", "from <script>\n\nSign in: https://mesh.test")
	if strings.Contains(laid, "<script>") || strings.Contains(laid, "<b>") || !strings.Contains(laid, `href="https://mesh.test"`) {
		t.Error("bad page: " + laid)
	}
	laid = page("Job", "Hello.\n\nName: <i>\nStatus: Failed\n\nView job: https://mesh.test/#/jobs/1\n\n"+Footer+" of tests.")
	for _, want := range []string{"&lt;i&gt;", "#b42318", `href="https://mesh.test/#/jobs/1"`, ">View job</a>", "of tests.", "cid:logo"} {
		if !strings.Contains(laid, want) {
			t.Errorf("missing %q in %s", want, laid)
		}
	}
	if s.Send(context.Background(), "a@b.test\r\nRCPT TO:<x@evil.test>", "s", "b") == nil {
		t.Error("a recipient with a line break was accepted")
	}
	if _, err := New("http://example.com", "a@b.test"); err == nil {
		t.Error("a web address was accepted")
	}
}
