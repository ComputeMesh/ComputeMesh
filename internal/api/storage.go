package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"computemesh/internal/ci"
	"computemesh/internal/s3"
	"computemesh/internal/store"
)

var (
	bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	regionName = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
)

// errStorageRole keeps the bucket to the people who run the account.
var errStorageRole = "only a company admin can manage storage"

// bucket opens the account's storage.
func (s *Server) bucket(ctx context.Context, account *int64) (s3.Bucket, error) {
	c, err := s.Sched.StorageOf(ctx, account)
	if err != nil {
		return s3.Bucket{}, err
	}
	secret, err := s.open(c.Secret)
	if err != nil {
		return s3.Bucket{}, errors.New("the stored secret key cannot be read: connect your storage again")
	}
	return s3.Bucket{Endpoint: c.Endpoint, Region: c.Region, Name: c.Bucket, Key: c.AccessKey, Secret: secret}, nil
}

// storageClient talks to the customer's storage, never to a private address
// unless the operator listed the host.
func (s *Server) storageClient(b s3.Bucket) *http.Client {
	if s.StorageClient != nil {
		return s.StorageClient
	}
	address := b.Endpoint
	if address == "" {
		address = "https://s3." + b.Region + ".amazonaws.com"
	}
	return ci.Client(address, s.CIHosts)
}

func (s *Server) getStorage(w http.ResponseWriter, r *http.Request, u store.User) {
	c, err := s.Sched.StorageOf(r.Context(), u.ID)
	if errors.Is(err, store.ErrNotFound) {
		reply(w, nil)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, c)
}

// storageAsk is a connection as it is typed in.
type storageAsk struct {
	store.Storage
	SecretKey string `json:"secret_key"`
}

// bucket tidies the connection and says what is wrong with it.
func (a storageAsk) bucket() (b s3.Bucket, wrong string) {
	b = s3.Bucket{Endpoint: strings.TrimRight(strings.TrimSpace(a.Endpoint), "/"), Region: strings.TrimSpace(a.Region),
		Name: strings.TrimSpace(a.Bucket), Key: strings.TrimSpace(a.AccessKey), Secret: strings.TrimSpace(a.SecretKey)}
	if b.Region == "" {
		b.Region = "us-east-1"
	}
	host := ""
	if b.Endpoint != "" {
		e, err := url.Parse(b.Endpoint)
		if err != nil || e.Scheme != "https" || e.Hostname() == "" || e.User != nil || e.Path != "" || e.RawQuery != "" {
			return b, "the service address must look like https://host, or be empty for Amazon S3"
		}
		host = strings.ToLower(e.Hostname())
	}
	if !bucketName.MatchString(b.Name) || !regionName.MatchString(b.Region) || b.Key == "" || b.Secret == "" {
		return b, "give a bucket name, region, access key and secret key"
	}
	if b.Azure() {
		if !strings.HasPrefix(host, strings.ToLower(b.Key)+".") {
			return b, "the storage account must be the first part of the service address"
		}
		if _, err := base64.StdEncoding.DecodeString(b.Secret); err != nil {
			return b, "that is not an access key of an Azure storage account"
		}
	}
	return b, ""
}

// checkStorage tries a connection, typed in or saved, and says what works. Only
// what is asked for is tried, because writing adds a file to the bucket.
func (s *Server) checkStorage(w http.ResponseWriter, r *http.Request, u store.User) {
	if u.Company && !u.CompanyAdmin {
		http.Error(w, errStorageRole, http.StatusForbidden)
		return
	}
	var req struct {
		storageAsk
		s3.Checks
		Saved bool `json:"saved"` // the connected bucket, not the one in this request
	}
	if !decode(w, r, &req) {
		return
	}
	folder := strings.Trim(strings.TrimSpace(req.Folder), "/")
	if len(folder) > 200 || strings.ContainsFunc(folder, unicode.IsControl) {
		http.Error(w, "that folder name is not valid", http.StatusBadRequest)
		return
	}
	if req.Checks.Folder = folder; folder != "" {
		req.Checks.Folder += "/"
	}
	if !req.List && !req.Read && !req.Write && !req.Delete {
		http.Error(w, "choose at least one check", http.StatusBadRequest)
		return
	}
	b, wrong := s3.Bucket{}, ""
	if req.Saved {
		var err error
		if b, err = s.bucket(r.Context(), u.ID); err != nil {
			fail(w, err)
			return
		}
	} else if b, wrong = req.bucket(); wrong != "" {
		http.Error(w, wrong, http.StatusBadRequest)
		return
	}
	// Finish also when the page is closed, so that the test file is deleted.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
	defer cancel()
	reply(w, b.Check(ctx, s.storageClient(b), req.Checks, "computemesh-test-"+Token()[:12]+".txt"))
}

func (s *Server) saveStorage(w http.ResponseWriter, r *http.Request, u store.User) {
	if u.Company && !u.CompanyAdmin {
		http.Error(w, errStorageRole, http.StatusForbidden)
		return
	}
	var req storageAsk
	if !decode(w, r, &req) {
		return
	}
	b, wrong := req.bucket()
	if wrong != "" {
		http.Error(w, wrong, http.StatusBadRequest)
		return
	}
	c := store.Storage{Endpoint: b.Endpoint, Region: b.Region, Bucket: b.Name, AccessKey: b.Key}
	// Try the keys now, so a mistake shows here and not in a failed job.
	if _, err := b.List(r.Context(), s.storageClient(b), ""); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var err error
	if c.Secret, err = s.seal(b.Secret); err == nil {
		err = s.Sched.SaveStorage(r.Context(), u.ID, c)
	}
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, c)
}

func (s *Server) removeStorage(w http.ResponseWriter, r *http.Request, u store.User) {
	if u.Company && !u.CompanyAdmin {
		http.Error(w, errStorageRole, http.StatusForbidden)
		return
	}
	if err := s.Sched.RemoveStorage(r.Context(), u.ID); err != nil {
		fail(w, err)
	}
}

// storageFiles lists the bucket so a file can be picked instead of typed.
func (s *Server) storageFiles(w http.ResponseWriter, r *http.Request, u store.User) {
	b, err := s.bucket(r.Context(), u.ID)
	if err != nil {
		fail(w, err)
		return
	}
	prefix := r.URL.Query().Get("prefix")
	if u.KeyRole != "" && u.KeyRole != "admin" && !strings.HasPrefix(prefix, keyInputs) {
		prefix = keyInputs
	}
	files, err := b.List(r.Context(), s.storageClient(b), prefix)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	reply(w, slices.DeleteFunc(files, func(o s3.Object) bool { return strings.HasSuffix(o.Key, "/") }))
}

// useStorage points a job at files in the bucket. It checks the input exists and
// makes the job's disk large enough for it, so nobody has to work that out.
func (s *Server) useStorage(ctx context.Context, j *store.Job) error {
	b, err := s.bucket(ctx, j.AccountID)
	if errors.Is(err, store.ErrNotFound) {
		return errors.New("connect your storage first, on the Storage page")
	}
	if err != nil {
		return err
	}
	if j.InputObject != "" {
		files, err := b.List(ctx, s.storageClient(b), j.InputObject)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(files, func(o s3.Object) bool { return o.Key == j.InputObject })
		if i < 0 {
			return fmt.Errorf("there is no file %q in your storage", j.InputObject)
		}
		if files[i].Size > 5<<30 {
			return errors.New("the file is larger than 5 GB")
		}
		// Twice the input, for the input and a result, and some room to work.
		j.DiskMB = max(j.DiskMB, int(min(files[i].Size>>20*2+512, 5120)))
	}
	if j.ModelObject != "" {
		files, err := b.List(ctx, s.storageClient(b), j.ModelObject)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(files, func(o s3.Object) bool { return o.Key == j.ModelObject })
		if i < 0 {
			return fmt.Errorf("there is no model file %q in your storage", j.ModelObject)
		}
		if files[i].Size > 5<<30 {
			return errors.New("the model file is larger than 5 GB")
		}
		var account int64
		if j.AccountID != nil {
			account = *j.AccountID
		}
		// One version of one file in one account: no other account can name it.
		sum := sha256.Sum256(fmt.Appendf(nil, "%d\n%s\n%s\n%d", account, j.ModelObject, files[i].ETag, files[i].Size))
		j.ModelID = hex.EncodeToString(sum[:])
		j.DiskMB = max(j.DiskMB, int(min(files[i].Size>>20+512, 5120)))
	}
	if j.Endpoint == 0 && j.OutputObject == "" && j.InputObject != "" {
		j.OutputObject = "computemesh-results/" + Token()[:12] + "/result"
	}
	return nil
}

// signStorage adds fresh links for a machine that is about to run the job.
func (s *Server) signStorage(ctx context.Context, j store.Job, in, out string) (string, string) {
	if j.InputObject == "" && j.OutputObject == "" {
		return in, out
	}
	b, err := s.bucket(ctx, j.AccountID)
	if err != nil {
		return in, out // the job then fails for lack of its input
	}
	ttl := time.Duration(j.TimeoutS)*time.Second + urlTTL
	if j.InputObject != "" {
		in = b.Link("GET", j.InputObject, ttl)
	}
	if j.OutputObject != "" {
		out = b.Link("PUT", j.OutputObject, ttl)
	}
	return in, out
}
