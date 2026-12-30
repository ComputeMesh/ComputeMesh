package s3

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"net/url"
	"strings"
	"time"
)

// azureHost ends the address of every Azure storage account.
const azureHost = ".blob.core.windows.net"

// Azure says whether the bucket is a container in Azure Blob Storage. There the
// Key is the name of the storage account and the Secret its access key.
func (b Bucket) Azure() bool {
	u, err := url.Parse(b.Endpoint)
	return b.azure || (err == nil && strings.HasSuffix(strings.ToLower(u.Hostname()), azureHost))
}

const azureVersion = "2021-12-02"

// azureLink signs one request to Azure: a "service SAS", which is what Azure
// calls a signed link. An empty key is the container itself, to list it.
func (b Bucket) azureLink(method, key string, query map[string]string, ttl time.Duration, now time.Time) string {
	may, kind := map[string]string{"GET": "r", "PUT": "cw", "DELETE": "d"}[method], "b"
	resource, path := "/blob/"+b.Key+"/"+b.Name, "/"+b.Name
	if key == "" {
		may, kind = "l", "c"
	} else {
		resource, path = resource+"/"+key, path+"/"+escape(key, false)
	}
	const stamp = "2006-01-02T15:04:05Z"
	// Clocks differ a little: valid from a few minutes ago.
	from, to := now.UTC().Add(-5*time.Minute).Format(stamp), now.UTC().Add(ttl).Format(stamp)
	secret, _ := base64.StdEncoding.DecodeString(b.Secret)
	m := hmac.New(sha256.New, secret)
	// In Azure's order. The empty ones are a stored policy, an address range,
	// a snapshot, an encryption scope and five answer headers.
	m.Write([]byte(strings.Join([]string{may, from, to, resource, "", "", "https", azureVersion, kind, "", "", "", "", "", "", ""}, "\n")))
	q := url.Values{"sp": {may}, "st": {from}, "se": {to}, "spr": {"https"}, "sv": {azureVersion}, "sr": {kind},
		"sig": {base64.StdEncoding.EncodeToString(m.Sum(nil))}}
	for k, v := range query {
		q.Set(k, v)
	}
	return b.Endpoint + path + "?" + q.Encode()
}

// azureList is Azure's answer to a list request.
type azureList struct {
	XMLName xml.Name
	Code    string `xml:"Code"`
	Blobs   []struct {
		Name string `xml:"Name"`
		Size int64  `xml:"Properties>Content-Length"`
		ETag string `xml:"Properties>Etag"`
	} `xml:"Blobs>Blob"`
}

// UploadHeader returns the header that an upload to a signed link needs, if any.
func UploadHeader(link string) (name, value string) {
	if u, err := url.Parse(link); err == nil && u.Query().Has("sig") && u.Query().Has("sv") {
		return "x-ms-blob-type", "BlockBlob"
	}
	return "", ""
}
