package api

import (
	"crypto/rsa"
	"errors"
	"net/http"
	"strings"

	"golang.org/x/crypto/ssh"

	"computemesh/internal/store"
)

// readSSHKey checks a public key a person pasted and writes it without its
// comment, which often names a person or a computer.
func readSSHKey(text string) (key, fingerprint string, err error) {
	if text = strings.TrimSpace(text); strings.Contains(text, "PRIVATE KEY") {
		return "", "", errors.New("this is a private key. Never share it. Paste the public one, the line in the file that ends in .pub")
	}
	bad := errors.New("give one SSH public key, such as the line in id_ed25519.pub")
	if len(text) > 4096 {
		return "", "", bad
	}
	k, _, _, rest, err := ssh.ParseAuthorizedKey([]byte(text))
	if err != nil || len(rest) > 0 {
		return "", "", bad
	}
	if k.Type() == "ssh-dss" {
		return "", "", errors.New("DSA keys are not safe any more: make a new one with ssh-keygen -t ed25519")
	}
	if c, ok := k.(ssh.CryptoPublicKey); ok {
		if r, ok := c.CryptoPublicKey().(*rsa.PublicKey); ok && r.N.BitLen() < 2048 {
			return "", "", errors.New("this RSA key is too short to be safe: make a new one with ssh-keygen -t ed25519")
		}
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k))), ssh.FingerprintSHA256(k), nil
}

// signedIn refuses access keys: a stolen one must not leave an SSH key behind.
func signedIn(w http.ResponseWriter, u store.User) bool {
	if u.KeyRole != "" {
		http.Error(w, "only a signed-in person can look after their SSH keys", http.StatusForbidden)
		return false
	}
	return true
}

func (s *Server) listSSHKeys(w http.ResponseWriter, r *http.Request, u store.User) {
	if !signedIn(w, u) {
		return
	}
	keys, err := s.Sched.SSHKeys(r.Context(), u)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, keys)
}

func (s *Server) addSSHKey(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct{ Name, Key string }
	if !signedIn(w, u) || !decode(w, r, &req) {
		return
	}
	k := store.SSHKey{Name: strings.TrimSpace(req.Name)}
	if k.Name == "" || len(k.Name) > 60 {
		http.Error(w, "give the key a name of at most 60 characters", http.StatusBadRequest)
		return
	}
	var err error
	if k.Key, k.Fingerprint, err = readSSHKey(req.Key); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	id, err := s.Sched.AddSSHKey(r.Context(), u, k)
	if errors.Is(err, store.ErrTooManySSHKeys) || errors.Is(err, store.ErrSSHKeyKnown) {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]int64{"id": id})
}

func (s *Server) deleteSSHKey(w http.ResponseWriter, r *http.Request, u store.User) {
	if !signedIn(w, u) {
		return
	}
	if err := s.Sched.DeleteSSHKey(r.Context(), u, pathID(r)); err != nil {
		fail(w, err)
	}
}
