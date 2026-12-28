package agent

import (
	"context"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
)

var region = regexp.MustCompile(`^[a-z0-9-]{3,40}$`)

// metadata is the address every large cloud answers on, from inside only.
const metadata = "http://169.254.169.254"

// Cloud asks the cloud provider where this machine is, for example
// "aws:eu-west-1". It is "" anywhere else.
func Cloud(ctx context.Context) string { return cloudAt(ctx, metadata) }

func cloudAt(ctx context.Context, base string) string {
	ctx, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	// Never through a proxy: the question is about this machine.
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil}}
	ask := func(method, url string, header ...string) string {
		req, err := http.NewRequestWithContext(ctx, method, base+url, nil)
		if err != nil {
			return ""
		}
		if len(header) == 2 {
			req.Header.Set(header[0], header[1])
		}
		res, err := client.Do(req)
		if err != nil {
			return ""
		}
		defer res.Body.Close()
		b, err := io.ReadAll(io.LimitReader(res.Body, 4096))
		if err != nil || res.StatusCode != http.StatusOK {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	named := func(cloud, where string) string {
		if region.MatchString(where) {
			return cloud + ":" + where
		}
		return ""
	}
	if token := ask("PUT", "/latest/api/token", "X-aws-ec2-metadata-token-ttl-seconds", "60"); token != "" {
		if r := named("aws", ask("GET", "/latest/meta-data/placement/region", "X-aws-ec2-metadata-token", token)); r != "" {
			return r
		}
	}
	// "projects/123/zones/europe-west1-b"
	if zone := path.Base(ask("GET", "/computeMetadata/v1/instance/zone", "Metadata-Flavor", "Google")); strings.Count(zone, "-") == 2 {
		if r := named("gcp", zone[:strings.LastIndex(zone, "-")]); r != "" {
			return r
		}
	}
	return named("azure", ask("GET", "/metadata/instance/compute/location?api-version=2021-02-01&format=text", "Metadata", "true"))
}
