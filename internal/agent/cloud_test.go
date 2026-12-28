package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCloud(t *testing.T) {
	for want, answers := range map[string]map[string]string{
		"aws:eu-west-1":    {"/latest/api/token": "t", "/latest/meta-data/placement/region": "eu-west-1"},
		"gcp:europe-west3": {"/computeMetadata/v1/instance/zone": "projects/1/zones/europe-west3-a"},
		"azure:westeurope": {"/metadata/instance/compute/location": "westeurope"},
		"":                 {},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if a, ok := answers[r.URL.Path]; ok {
				_, _ = w.Write([]byte(a))
				return
			}
			http.NotFound(w, r)
		}))
		if got := cloudAt(context.Background(), srv.URL); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		srv.Close()
	}
}
