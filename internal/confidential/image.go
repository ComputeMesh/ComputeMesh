package confidential

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
)

// The machine's owner fetches a job's image, so the virtual machine checks every
// byte of it against the digest in the sealed job.

const (
	maxManifest = 4 << 20
	// MaxImage is the largest image, unpacked, as it is held in memory.
	MaxImage = 16 << 30
	accept   = "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"
)

var (
	reference = regexp.MustCompile(`^([a-zA-Z0-9._:/-]+?)(?::[\w.-]+)?@(sha256:[0-9a-f]{64})$`)
	digestOK  = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	challenge = regexp.MustCompile(`(\w+)="([^"]*)"`)
)

type descriptor struct {
	MediaType string `json:"mediaType"`
	Digest    string `json:"digest"`
	Size      int64  `json:"size"`
	Platform  struct {
		OS   string `json:"os"`
		Arch string `json:"architecture"`
	} `json:"platform"`
}

type manifest struct {
	Manifests []descriptor `json:"manifests"`
	Config    descriptor   `json:"config"`
	Layers    []descriptor `json:"layers"`
}

// ImageConfig is how the image wants to be started.
type ImageConfig struct {
	Config struct {
		Entrypoint, Cmd, Env []string
		WorkingDir           string
	} `json:"config"`
}

func parseManifest(raw []byte) (m manifest, err error) {
	if err = json.Unmarshal(raw, &m); err != nil {
		return m, errors.New("the image's manifest is not readable")
	}
	for _, d := range append(append([]descriptor{m.Config}, m.Layers...), m.Manifests...) {
		if d.Digest != "" && !digestOK.MatchString(d.Digest) || d.Size < 0 {
			return m, errors.New("the image's manifest is not usable")
		}
	}
	return m, nil
}

// pick finds the image for these machines in an index of several.
func (m manifest) pick() (string, error) {
	for _, d := range m.Manifests {
		if d.Platform.OS == "linux" && d.Platform.Arch == "amd64" {
			return d.Digest, nil
		}
	}
	return "", errors.New("the image is not made for linux/amd64")
}

// ParseImage splits a pinned image name into its registry, repository and digest.
func ParseImage(image string) (registry, repo, digest string, err error) {
	m := reference.FindStringSubmatch(image)
	if m == nil {
		return "", "", "", errors.New("the image must be pinned by digest: name@sha256:DIGEST")
	}
	registry, repo = "registry-1.docker.io", m[1]
	if first, rest, ok := strings.Cut(repo, "/"); ok && (strings.ContainsAny(first, ".:") || first == "localhost") {
		registry, repo = first, rest
	} else if !ok {
		repo = "library/" + repo
	}
	if registry == "docker.io" {
		registry = "registry-1.docker.io"
	}
	return registry, repo, m[2], nil
}

type registryClient struct {
	http  *http.Client
	base  string
	repo  string
	token string
}

func (c *registryClient) get(ctx context.Context, kind, digest string) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, "GET", c.base+"/v2/"+c.repo+"/"+kind+"/"+digest, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", accept)
		if c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		}
		res, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		if res.StatusCode == http.StatusOK {
			return res, nil
		}
		res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized || attempt > 0 {
			return nil, fmt.Errorf("the image registry answered %s (confidential jobs use public images)", res.Status)
		}
		if err := c.login(ctx, res.Header.Get("WWW-Authenticate")); err != nil {
			return nil, err
		}
	}
}

// login gets the anonymous token public registries ask for.
func (c *registryClient) login(ctx context.Context, header string) error {
	said := map[string]string{}
	for _, m := range challenge.FindAllStringSubmatch(header, -1) {
		said[m[1]] = m[2]
	}
	at, err := url.Parse(said["realm"])
	if err != nil || at.Scheme != "https" {
		return errors.New("the image registry asks for a sign-in; confidential jobs use public images")
	}
	at.RawQuery = url.Values{"service": {said["service"]}, "scope": {"repository:" + c.repo + ":pull"}}.Encode()
	req, err := http.NewRequestWithContext(ctx, "GET", at.String(), nil)
	if err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var out struct {
		Token  string `json:"token"`
		Access string `json:"access_token"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out) != nil {
		return errors.New("the image registry gave no access")
	}
	if c.token = out.Token; c.token == "" {
		c.token = out.Access
	}
	return nil
}

func checked(r io.Reader, digest string, size int64) *checkedReader {
	h := sha256.New()
	return &checkedReader{r: io.TeeReader(io.LimitReader(r, size+1), h), h: h, digest: digest}
}

type checkedReader struct {
	r      io.Reader
	h      hash.Hash
	digest string
}

func (c *checkedReader) Read(p []byte) (int, error) { return c.r.Read(p) }

// finish reads what is left and says whether it was what the digest promised.
func (c *checkedReader) finish() error {
	if _, err := io.Copy(io.Discard, c.r); err != nil {
		return err
	}
	if "sha256:"+hex.EncodeToString(c.h.Sum(nil)) != c.digest {
		return errors.New("part of the image does not match its digest")
	}
	return nil
}

// Fetch writes an image to an archive the virtual machine reads, and returns
// how much memory it takes unpacked.
func Fetch(ctx context.Context, client *http.Client, image string, to io.Writer) (unpacked int64, err error) {
	registry, repo, digest, err := ParseImage(image)
	if err != nil {
		return 0, err
	}
	return fetch(ctx, &registryClient{http: client, base: "https://" + registry, repo: repo}, digest, to)
}

func fetch(ctx context.Context, c *registryClient, digest string, to io.Writer) (unpacked int64, err error) {
	w := tar.NewWriter(to)
	small := func(kind, digest string) ([]byte, error) {
		res, err := c.get(ctx, kind, digest)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		r := checked(res.Body, digest, maxManifest)
		raw, err := io.ReadAll(r)
		if err == nil {
			err = r.finish()
		}
		if err == nil {
			err = w.WriteHeader(&tar.Header{Name: digest, Mode: 0o444, Size: int64(len(raw)), Typeflag: tar.TypeReg})
		}
		if err == nil {
			_, err = w.Write(raw)
		}
		return raw, err
	}
	raw, err := small("manifests", digest)
	if err != nil {
		return 0, err
	}
	m, err := parseManifest(raw)
	if err != nil {
		return 0, err
	}
	if len(m.Manifests) > 0 {
		if digest, err = m.pick(); err != nil {
			return 0, err
		}
		if raw, err = small("manifests", digest); err != nil {
			return 0, err
		}
		if m, err = parseManifest(raw); err != nil {
			return 0, err
		}
	}
	if _, err := small("blobs", m.Config.Digest); err != nil {
		return 0, err
	}
	for _, l := range m.Layers {
		if !strings.HasSuffix(l.MediaType, "gzip") {
			return 0, fmt.Errorf("the image has a layer of a kind that is not supported (%.80s); build it with gzip layers", l.MediaType)
		}
		res, err := c.get(ctx, "blobs", l.Digest)
		if err != nil {
			return 0, err
		}
		n, err := fetchLayer(w, res.Body, l, MaxImage-unpacked)
		res.Body.Close()
		if err != nil {
			return 0, err
		}
		unpacked += n
	}
	return unpacked, w.Close()
}

// fetchLayer copies a layer and counts what it unpacks to.
func fetchLayer(w *tar.Writer, from io.Reader, l descriptor, room int64) (int64, error) {
	if err := w.WriteHeader(&tar.Header{Name: l.Digest, Mode: 0o444, Size: l.Size, Typeflag: tar.TypeReg}); err != nil {
		return 0, err
	}
	r := checked(from, l.Digest, l.Size)
	z, err := gzip.NewReader(io.TeeReader(r, w))
	if err != nil {
		return 0, err
	}
	var size int64
	files := tar.NewReader(z)
	for {
		h, err := files.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, err
		}
		if size += h.Size + 4096; size > room {
			return 0, fmt.Errorf("the image is larger than %d GB unpacked", MaxImage>>30)
		}
	}
	// Whatever follows the archive still belongs to the layer.
	if _, err := io.Copy(io.Discard, io.LimitReader(z, room)); err != nil {
		return 0, err
	}
	r.r = io.TeeReader(r.r, w)
	return size, r.finish()
}

// Unpack reads an archive written by Fetch into root. It trusts nothing but the
// digest: when it returns no error, root is that image.
func Unpack(from io.Reader, digest string, root *os.Root) (config ImageConfig, err error) {
	r := tar.NewReader(from)
	next := func(digest string) (*checkedReader, error) {
		h, err := r.Next()
		if err != nil || h.Name != digest || h.Typeflag != tar.TypeReg {
			return nil, errors.New("the machine did not deliver the image that was asked for")
		}
		return checked(r, digest, h.Size), nil
	}
	small := func(digest string) ([]byte, error) {
		c, err := next(digest)
		if err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(io.LimitReader(c, maxManifest+1))
		if err != nil {
			return nil, err
		}
		return raw, c.finish()
	}
	raw, err := small(digest)
	if err != nil {
		return config, err
	}
	m, err := parseManifest(raw)
	if err != nil {
		return config, err
	}
	if len(m.Manifests) > 0 {
		if digest, err = m.pick(); err != nil {
			return config, err
		}
		if raw, err = small(digest); err != nil {
			return config, err
		}
		if m, err = parseManifest(raw); err != nil {
			return config, err
		}
	}
	if raw, err = small(m.Config.Digest); err != nil {
		return config, err
	}
	if err = json.Unmarshal(raw, &config); err != nil {
		return config, errors.New("the image's configuration is not readable")
	}
	for _, l := range m.Layers {
		c, err := next(l.Digest)
		if err != nil {
			return config, err
		}
		if err := unpackLayer(c, root); err != nil {
			return config, fmt.Errorf("unpacking the image: %w", err)
		}
		if err := c.finish(); err != nil {
			return config, err
		}
	}
	return config, nil
}

func unpackLayer(from io.Reader, root *os.Root) error {
	z, err := gzip.NewReader(from)
	if err != nil {
		return err
	}
	r := tar.NewReader(z)
	made := map[string]bool{} // by this layer, so not for its own whiteouts
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(path.Clean("/"+h.Name), "/")
		if name == "" {
			continue
		}
		dir, base := path.Split(name)
		dir = strings.TrimSuffix(dir, "/")
		if dir != "" {
			if err := root.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		if base == ".wh..wh..opq" {
			if err := clear(root, dir, made); err != nil {
				return err
			}
			continue
		}
		if gone, ok := strings.CutPrefix(base, ".wh."); ok {
			if gone == "" || gone == "." || gone == ".." {
				return errors.New("a layer removes a file without a name")
			}
			if err := root.RemoveAll(path.Join(dir, gone)); err != nil {
				return err
			}
			continue
		}
		made[name] = true
		mode := h.FileInfo().Mode()
		old, err := root.Lstat(name)
		if err == nil && !(old.IsDir() && h.Typeflag == tar.TypeDir) {
			if err := root.RemoveAll(name); err != nil {
				return err
			}
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.Mkdir(name, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
				return err
			}
		case tar.TypeReg:
			f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, r)
			if err := errors.Join(err, f.Close()); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := root.Symlink(h.Linkname, name); err != nil {
				return err
			}
		case tar.TypeLink:
			if err := root.Link(strings.TrimPrefix(path.Clean("/"+h.Linkname), "/"), name); err != nil {
				return err
			}
			continue // it has the rights of the file it names
		default:
			continue // devices and pipes: a job needs none from its image
		}
		// Owners first: changing them clears the special mode bits.
		if err := root.Lchown(name, h.Uid, h.Gid); err != nil && os.Geteuid() == 0 {
			return err
		}
		if h.Typeflag != tar.TypeSymlink {
			if err := root.Chmod(name, mode.Perm()|mode&(fs.ModeSticky|fs.ModeSetuid|fs.ModeSetgid)); err != nil {
				return err
			}
		}
	}
}

// clear empties a directory of what earlier layers put there.
func clear(root *os.Root, dir string, made map[string]bool) error {
	if dir == "" {
		dir = "."
	}
	d, err := root.Open(dir)
	if err != nil {
		return err
	}
	names, err := d.Readdirnames(-1)
	d.Close()
	if err != nil {
		return err
	}
	for _, n := range names {
		if p := path.Join(dir, n); !made[p] {
			if err := root.RemoveAll(p); err != nil {
				return err
			}
		}
	}
	return nil
}
