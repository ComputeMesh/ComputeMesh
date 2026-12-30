// Package s3 signs links to a customer's S3-compatible storage and lists it.
// It is the small part of AWS Signature Version 4 that needs no SDK.
package s3

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Bucket is one bucket and the credentials for it. An empty Endpoint means AWS.
type Bucket struct {
	Endpoint string // https://host[:port] of a compatible service
	Region   string
	Name     string
	Key      string
	Secret   string
}

// Object is one file in a bucket.
type Object struct {
	Key  string `xml:"Key" json:"key"`
	Size int64  `xml:"Size" json:"size"`
	ETag string `xml:"ETag" json:"-"`
}

// escape encodes as the signature requires: everything but unreserved characters.
func escape(s string, slash bool) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~' || (c == '/' && !slash) {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func mac(key []byte, s string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(s))
	return m.Sum(nil)
}

// sign returns a link allowing one request until ttl passes.
func (b Bucket) sign(method, key string, query map[string]string, ttl time.Duration, now time.Time) string {
	var scheme, host, path string
	if b.Endpoint == "" {
		host = b.Name + ".s3." + b.Region + ".amazonaws.com"
		if b.Region == "us-east-1" {
			host = b.Name + ".s3.amazonaws.com"
		}
		scheme, path = "https", "/"+escape(key, false)
	} else {
		u, _ := url.Parse(b.Endpoint)
		scheme, host, path = u.Scheme, u.Host, "/"+b.Name+"/"+escape(key, false)
		if key == "" {
			path = "/" + b.Name
		}
	}
	ttl = min(ttl, 7*24*time.Hour) // storage accepts no longer ones
	day, stamp := now.UTC().Format("20060102"), now.UTC().Format("20060102T150405Z")
	scope := day + "/" + b.Region + "/s3/aws4_request"
	q := map[string]string{"X-Amz-Algorithm": "AWS4-HMAC-SHA256", "X-Amz-Credential": b.Key + "/" + scope,
		"X-Amz-Date": stamp, "X-Amz-Expires": fmt.Sprint(int(ttl.Seconds())), "X-Amz-SignedHeaders": "host"}
	for k, v := range query {
		q[k] = v
	}
	var pairs []string
	for k, v := range q {
		pairs = append(pairs, escape(k, true)+"="+escape(v, true))
	}
	sort.Strings(pairs)
	enc := strings.Join(pairs, "&")
	request := method + "\n" + path + "\n" + enc + "\nhost:" + host + "\n\nhost\nUNSIGNED-PAYLOAD"
	sum := sha256.Sum256([]byte(request))
	k := []byte("AWS4" + b.Secret)
	for _, part := range []string{day, b.Region, "s3", "aws4_request"} {
		k = mac(k, part)
	}
	sig := hex.EncodeToString(mac(k, "AWS4-HMAC-SHA256\n"+stamp+"\n"+scope+"\n"+hex.EncodeToString(sum[:])))
	return scheme + "://" + host + path + "?" + enc + "&X-Amz-Signature=" + sig
}

// Link signs a GET or PUT of one object.
func (b Bucket) Link(method, key string, ttl time.Duration) string {
	return b.sign(method, key, nil, ttl, time.Now())
}

// maxList is far more than a list of 1000 files needs. The address is the
// customer's, so its answer must not be able to fill the server's memory.
const maxList = 16 << 20

// List returns up to 1000 objects whose key starts with prefix.
func (b Bucket) List(ctx context.Context, client *http.Client, prefix string) ([]Object, error) {
	link := b.sign("GET", "", map[string]string{"list-type": "2", "prefix": prefix}, time.Minute, time.Now())
	req, err := http.NewRequestWithContext(ctx, "GET", link, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		// The error carries the signed link; keep only the cause.
		var e *url.Error
		if errors.As(err, &e) {
			err = e.Err
		}
		return nil, fmt.Errorf("cannot reach the storage: %w", err)
	}
	defer res.Body.Close()
	var out struct {
		Code     string   `xml:"Code"`
		Contents []Object `xml:"Contents"`
	}
	decodeErr := xml.NewDecoder(io.LimitReader(res.Body, maxList)).Decode(&out)
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the storage refused: %s %s", res.Status, out.Code)
	}
	return out.Contents, decodeErr
}
