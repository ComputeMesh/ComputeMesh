package api

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"unicode"

	"computemesh/internal/store"
)

// LinkAddresses is the most private addresses a machine tells its group.
const LinkAddresses = 8

// GroupPort is where machines of a group answer each other, if it is free.
const GroupPort = 26170

// LinkOrder tells a machine to check its group's private network.
type LinkOrder struct {
	Word  string     `json:"word"` // the same for all of them, new for each check
	Peers []LinkPeer `json:"peers"`
}

type LinkPeer struct {
	ID        int64    `json:"id"`
	Addresses []string `json:"addresses"` // empty: not ready yet
	Speed     bool     `json:"speed"`     // measure it too
}

type LinkResult = store.Link

var shared = netip.MustParsePrefix("100.64.0.0/10") // private networks between places use it as well

// PrivateAddress reports whether an address is of a private network. The
// machine itself and link-local addresses, where cloud providers answer, are not.
func PrivateAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsPrivate() || shared.Contains(ip)
}

// shortName is a name that a provider gives to machines; "" is none.
func shortName(name string) bool {
	return len([]rune(name)) <= 40 && !strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) })
}

const badTags = "use at most 5 tags of up to 40 characters each, separated by commas"

// tagList tidies the tags a provider wrote, separated by commas: no empty ones
// and none twice.
func tagList(text string) (string, bool) {
	var tags []string
	for tag := range strings.SplitSeq(text, ",") {
		tag = strings.TrimSpace(tag)
		if tag == "" || slices.ContainsFunc(tags, func(t string) bool { return strings.EqualFold(t, tag) }) {
			continue
		}
		if tags = append(tags, tag); len(tags) > 5 || !shortName(tag) {
			return "", false
		}
	}
	return strings.Join(tags, ", "), true
}

// setGroup names the machines of a private network, or with none of them ends the group.
func (s *Server) setGroup(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Name  string  `json:"name"`
		Nodes []int64 `json:"node_ids"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || !shortName(req.Name) {
		http.Error(w, "give the group a name of 1 to 40 characters", http.StatusBadRequest)
		return
	}
	seen := map[int64]bool{}
	for _, id := range req.Nodes {
		seen[id] = true
	}
	if len(seen) != len(req.Nodes) || len(req.Nodes) > store.MaxGroup {
		http.Error(w, "choose up to 50 different machines", http.StatusBadRequest)
		return
	}
	if req.Nodes == nil {
		req.Nodes = []int64{}
	}
	if err := s.Sched.SetGroup(r.Context(), u, req.Name, req.Nodes); err != nil {
		fail(w, err)
	}
}

func (s *Server) checkGroup(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Sched.CheckGroup(r.Context(), u, strings.TrimSpace(req.Name)); err != nil {
		fail(w, err)
	}
}

func privateAddresses(list []string) bool {
	ok := len(list) <= LinkAddresses
	for _, a := range list {
		p, err := netip.ParseAddrPort(a)
		ok = ok && err == nil && PrivateAddress(p.Addr()) && p.Port() >= 1024
	}
	return ok
}

func (s *Server) linkOrder(r *http.Request, node int64) (*LinkOrder, error) {
	word, peers, err := s.Sched.GroupOrder(r.Context(), node)
	if err != nil || word == "" {
		return nil, err
	}
	o := &LinkOrder{Word: word}
	for _, p := range peers {
		o.Peers = append(o.Peers, LinkPeer(p))
	}
	return o, nil
}

// linkOpen is a machine saying at which private addresses it answers its group.
func (s *Server) linkOpen(w http.ResponseWriter, r *http.Request, node int64) {
	var req struct {
		Word      string   `json:"word"`
		Addresses []string `json:"addresses"`
	}
	if pathID(r) != node {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if !decode(w, r, &req) {
		return
	}
	if !privateAddresses(req.Addresses) {
		http.Error(w, "bad addresses", http.StatusBadRequest)
		return
	}
	if err := s.Sched.SetLinkAddresses(r.Context(), node, req.Word, req.Addresses); err != nil {
		fail(w, err)
	}
}

// linked is a machine saying which others it reached.
func (s *Server) linked(w http.ResponseWriter, r *http.Request, node int64) {
	var req struct {
		Word  string       `json:"word"`
		Links []LinkResult `json:"links"`
	}
	if pathID(r) != node {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if !decode(w, r, &req) {
		return
	}
	if len(req.Links) == 0 || len(req.Links) > store.MaxGroup {
		http.Error(w, "bad links", http.StatusBadRequest)
		return
	}
	if err := s.Sched.AddLinks(r.Context(), node, req.Word, req.Links); err != nil {
		fail(w, err)
	}
}
