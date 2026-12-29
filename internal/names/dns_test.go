package names

import (
	"context"
	"net"
	"strings"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

func TestDNS(t *testing.T) {
	z := &Zone{Domain: "apps.example", NS: "mesh.example", Address: func(_ context.Context, node int64) (string, error) {
		return map[int64]string{7: "203.0.113.10", 8: "gpu.example.com", 9: "2001:db8::5"}[node], nil
	}}
	z.challenge("_acme-challenge.m7.apps.example", "proof", true)
	ask := func(name string, kind dnsmessage.Type) (dnsmessage.Message, string) {
		q := dnsmessage.Message{Header: dnsmessage.Header{ID: 5, RecursionDesired: true},
			Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName(name), Type: kind, Class: dnsmessage.ClassINET}}}
		raw, err := q.Pack()
		if err != nil {
			t.Fatal(err)
		}
		var m dnsmessage.Message
		if err := m.Unpack(z.answer(raw, maxAnswer)); err != nil {
			t.Fatal(name, err)
		}
		if m.ID != 5 || !m.Response || m.RecursionAvailable || m.Questions[0].Name.String() != name {
			t.Errorf("%s: %+v", name, m.Header)
		}
		got := strings.TrimPrefix(m.RCode.String(), "RCode")
		for _, a := range m.Answers {
			switch b := a.Body.(type) {
			case *dnsmessage.AResource:
				got += " " + net.IP(b.A[:]).String()
			case *dnsmessage.AAAAResource:
				got += " " + net.IP(b.AAAA[:]).String()
			case *dnsmessage.CNAMEResource:
				got += " " + b.CNAME.String()
			case *dnsmessage.TXTResource:
				got += " " + b.TXT[0]
			case *dnsmessage.NSResource:
				got += " " + b.NS.String()
			case *dnsmessage.SOAResource:
				got += " soa"
			}
		}
		return m, got
	}
	for _, c := range []struct {
		name string
		kind dnsmessage.Type
		want string
	}{
		{"p42.m7.apps.example.", dnsmessage.TypeA, "Success 203.0.113.10"},
		{"P42.M7.aPPs.Example.", dnsmessage.TypeA, "Success 203.0.113.10"},
		{"p42.m7.apps.example.", dnsmessage.TypeAAAA, "Success"},
		{"p42.m7.apps.example.", dnsmessage.Type(257), "Success"}, // CAA
		{"p42.m9.apps.example.", dnsmessage.TypeAAAA, "Success 2001:db8::5"},
		{"p1.m8.apps.example.", dnsmessage.TypeA, "Success gpu.example.com."},
		{"p1.m3.apps.example.", dnsmessage.TypeA, "NameError"},
		{"p0.m7.apps.example.", dnsmessage.TypeA, "NameError"},
		{"x.p1.m7.apps.example.", dnsmessage.TypeA, "NameError"},
		{"m7.apps.example.", dnsmessage.TypeA, "Success"},
		{"_acme-challenge.m7.apps.example.", dnsmessage.TypeTXT, "Success proof"},
		{"_acme-challenge.m8.apps.example.", dnsmessage.TypeTXT, "Success"},
		{"apps.example.", dnsmessage.TypeNS, "Success mesh.example."},
		{"apps.example.", dnsmessage.TypeSOA, "Success soa"},
		{"mesh.example.", dnsmessage.TypeA, "Refused"},
		{"evilapps.example.", dnsmessage.TypeA, "Refused"},
	} {
		m, got := ask(c.name, c.kind)
		if got != c.want {
			t.Errorf("%s %v: %q, want %q", c.name, c.kind, got, c.want)
		}
		if got != "Refused" && len(m.Answers) == 0 && len(m.Authorities) != 1 {
			t.Errorf("%s %v: no SOA with an empty answer", c.name, c.kind)
		}
	}
	z.challenge("_acme-challenge.m7.apps.example", "", false)
	if _, got := ask("_acme-challenge.m7.apps.example.", dnsmessage.TypeTXT); got != "Success" {
		t.Error("the challenge stayed: ", got)
	}
	for _, junk := range [][]byte{nil, {1}, make([]byte, 12), []byte(strings.Repeat("\xff", 40))} {
		z.answer(junk, maxAnswer)
	}
}

func FuzzAnswer(f *testing.F) {
	z := &Zone{Domain: "apps.example", NS: "mesh.example", Address: func(context.Context, int64) (string, error) { return "203.0.113.1", nil }}
	f.Add([]byte("\x00\x05\x01\x00\x00\x01\x00\x00\x00\x00\x00\x00\x02p1\x02m7\x04apps\x07example\x00\x00\x01\x00\x01"))
	f.Fuzz(func(t *testing.T, q []byte) {
		if out := z.answer(q, maxAnswer); len(out) > maxAnswer {
			t.Fatal(len(out))
		}
	})
}
