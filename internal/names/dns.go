// Package names gives web apps in pods an address: it answers DNS for them and
// gets their machines' certificates. Browsers then reach the machine directly,
// so no app traffic passes through ComputeMesh.
//
// p42.m7.apps.example is the app of job 42 on machine 7. A certificate covers
// one machine, *.m7.apps.example, and its key never leaves that machine.
package names

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// Zone answers for one domain whose NS record points at this server.
type Zone struct {
	Domain string // lower case, without a dot at the end
	NS     string // this server's own name, outside Domain
	// Address returns the public address or host name of a machine; "" if none.
	Address func(ctx context.Context, node int64) (string, error)

	mu  sync.Mutex
	txt map[string][]string // challenges, by name

	acme issuer
}

const (
	ttl       = 60
	dnsWait   = 5 * time.Second
	maxQuery  = 1232
	maxAnswer = 1232
	maxDNS    = 256 // questions answered at once
)

// Host is the name of a job's app.
func (z *Zone) Host(job, node int64) string {
	return "p" + strconv.FormatInt(job, 10) + "." + z.machine(node)
}

// Wildcard is the name a machine's certificate is for.
func (z *Zone) Wildcard(node int64) string { return "*." + z.machine(node) }

func (z *Zone) machine(node int64) string { return "m" + strconv.FormatInt(node, 10) + "." + z.Domain }

func (z *Zone) challenge(name string, value string, on bool) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.txt == nil {
		z.txt = map[string][]string{}
	}
	if on {
		z.txt[name] = append(z.txt[name], value)
		return
	}
	delete(z.txt, name)
}

var (
	appName     = regexp.MustCompile(`^p[1-9][0-9]{0,17}\.m([1-9][0-9]{0,17})$`)
	machineName = regexp.MustCompile(`^m[1-9][0-9]{0,17}$`)
)

// Serve answers on both transports until one of them fails.
func (z *Zone) Serve(udp net.PacketConn, tcp net.Listener) error {
	failed := make(chan error, 2)
	busy := make(chan struct{}, maxDNS)
	go func() {
		for {
			buf := make([]byte, maxQuery)
			n, from, err := udp.ReadFrom(buf)
			if err != nil {
				failed <- err
				return
			}
			select {
			case busy <- struct{}{}:
			default:
				continue // too much at once: the asker tries again
			}
			go func() {
				defer func() { <-busy }()
				if out := z.answer(buf[:n], maxAnswer); out != nil {
					_, _ = udp.WriteTo(out, from)
				}
			}()
		}
	}()
	go func() {
		for {
			c, err := tcp.Accept()
			if err != nil {
				failed <- err
				return
			}
			select {
			case busy <- struct{}{}:
			default:
				c.Close()
				continue
			}
			go func() {
				defer func() { c.Close(); <-busy }()
				_ = c.SetDeadline(time.Now().Add(dnsWait))
				var size [2]byte
				if _, err := io.ReadFull(c, size[:]); err != nil {
					return
				}
				query := make([]byte, min(int(binary.BigEndian.Uint16(size[:])), maxQuery))
				if _, err := io.ReadFull(c, query); err != nil {
					return
				}
				if out := z.answer(query, 1<<16-1); out != nil {
					_, _ = c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(out))), out...))
				}
			}()
		}
	}()
	return <-failed
}

// answer builds the reply to one question; nil if there should be none.
func (z *Zone) answer(query []byte, most int) []byte {
	var p dnsmessage.Parser
	head, err := p.Start(query)
	if err != nil || head.Response {
		return nil
	}
	reply := dnsmessage.Message{Header: dnsmessage.Header{ID: head.ID, Response: true, OpCode: head.OpCode, RecursionDesired: head.RecursionDesired}}
	pack := func(code dnsmessage.RCode) []byte {
		reply.RCode = code
		out, err := reply.Pack()
		if err != nil {
			return nil
		}
		if len(out) > most {
			reply.Truncated, reply.Answers, reply.Authorities = true, nil, nil
			if out, err = reply.Pack(); err != nil {
				return nil
			}
		}
		return out
	}
	if head.OpCode != 0 {
		return pack(dnsmessage.RCodeNotImplemented)
	}
	q, err := p.Question()
	if err != nil {
		return pack(dnsmessage.RCodeFormatError)
	}
	reply.Questions = []dnsmessage.Question{q}
	name := strings.ToLower(strings.TrimSuffix(q.Name.String(), "."))
	rest, inside := strings.CutSuffix(name, "."+z.Domain)
	if name == z.Domain {
		rest, inside = "", true
	}
	if !inside || q.Class != dnsmessage.ClassINET {
		return pack(dnsmessage.RCodeRefused)
	}
	apex, err1 := dnsmessage.NewName(z.Domain + ".")
	ns, err2 := dnsmessage.NewName(z.NS + ".")
	if err1 != nil || err2 != nil {
		return pack(dnsmessage.RCodeServerFailure)
	}
	reply.Authoritative = true
	add := func(kind dnsmessage.Type, body dnsmessage.ResourceBody) {
		reply.Answers = append(reply.Answers, dnsmessage.Resource{
			Header: dnsmessage.ResourceHeader{Name: q.Name, Type: kind, Class: dnsmessage.ClassINET, TTL: ttl}, Body: body})
	}
	soa := &dnsmessage.SOAResource{NS: ns, MBox: apex, Serial: 1, Refresh: 3600, Retry: 600, Expire: 86400, MinTTL: ttl}
	code := dnsmessage.RCodeSuccess
	app := appName.FindStringSubmatch(rest)
	challenged, isChallenge := strings.CutPrefix(rest, "_acme-challenge.")
	switch {
	case rest == "":
		switch q.Type {
		case dnsmessage.TypeSOA:
			add(q.Type, soa)
		case dnsmessage.TypeNS:
			add(q.Type, &dnsmessage.NSResource{NS: ns})
		}
	case isChallenge && machineName.MatchString(challenged):
		if q.Type == dnsmessage.TypeTXT {
			z.mu.Lock()
			for _, v := range z.txt[name] {
				add(q.Type, &dnsmessage.TXTResource{TXT: []string{v}})
			}
			z.mu.Unlock()
		}
	case app != nil:
		node, _ := strconv.ParseInt(app[1], 10, 64)
		ctx, stop := context.WithTimeout(context.Background(), dnsWait)
		at, err := z.Address(ctx, node)
		stop()
		if err != nil {
			return pack(dnsmessage.RCodeServerFailure)
		}
		ip, err := netip.ParseAddr(at)
		switch {
		case at == "":
			code = dnsmessage.RCodeNameError
		case err != nil:
			// A host name: the asker looks that up itself.
			to, err := dnsmessage.NewName(strings.TrimSuffix(at, ".") + ".")
			if err != nil {
				return pack(dnsmessage.RCodeServerFailure)
			}
			add(dnsmessage.TypeCNAME, &dnsmessage.CNAMEResource{CNAME: to})
		case ip.Unmap().Is4() && q.Type == dnsmessage.TypeA:
			add(q.Type, &dnsmessage.AResource{A: ip.Unmap().As4()})
		case !ip.Unmap().Is4() && q.Type == dnsmessage.TypeAAAA:
			add(q.Type, &dnsmessage.AAAAResource{AAAA: ip.As16()})
		}
	case machineName.MatchString(rest):
		// It has names below it, but no records of its own.
	default:
		code = dnsmessage.RCodeNameError
	}
	if len(reply.Answers) == 0 {
		reply.Authorities = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: apex, Type: dnsmessage.TypeSOA, Class: dnsmessage.ClassINET, TTL: ttl}, Body: soa}}
	}
	return pack(code)
}
