// Package update replaces the agent with a newer build, only if it is signed
// with the release key, which the server does not need to hold.
package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
)

// Manifest describes one published build.
type Manifest struct {
	Version   int64  `json:"version"` // build time; only newer is installed
	SHA256    string `json:"sha256"`
	Signature []byte `json:"signature"`
}

func message(name string, m Manifest) []byte {
	return []byte("computemesh-agent\n" + name + "\n" + strconv.FormatInt(m.Version, 10) + "\n" + m.SHA256)
}

// Sign makes the manifest of a build. name includes its system and processor.
func Sign(key ed25519.PrivateKey, name string, version int64, binary []byte) Manifest {
	sum := sha256.Sum256(binary)
	m := Manifest{Version: version, SHA256: hex.EncodeToString(sum[:])}
	m.Signature = ed25519.Sign(key, message(name, m))
	return m
}

const maxSize = 200 << 20

// Apply fetches server's build called name and, if it is newer than current and
// properly signed, puts it in place of the program at path.
func Apply(ctx context.Context, client *http.Client, server, name, publicKey string, current int64, path string) (bool, error) {
	key, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return false, errors.New("this agent has no usable update key")
	}
	get := func(file string, limit int64) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, "GET", server+"/downloads/"+file, nil)
		if err != nil {
			return nil, err
		}
		res, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s: %s", file, res.Status)
		}
		return io.ReadAll(io.LimitReader(res.Body, limit))
	}
	data, err := get(name+".json", 4096)
	if err != nil {
		return false, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return false, err
	}
	if !ed25519.Verify(key, message(name, m), m.Signature) {
		return false, errors.New("the update is not signed with the release key")
	}
	if m.Version <= current {
		return false, nil
	}
	binary, err := get(name, maxSize)
	if err != nil {
		return false, err
	}
	if sum := sha256.Sum256(binary); hex.EncodeToString(sum[:]) != m.SHA256 {
		return false, errors.New("the download does not match the signed update")
	}
	if err := os.WriteFile(path+".new", binary, 0o755); err != nil {
		return false, err
	}
	return true, os.Rename(path+".new", path)
}
