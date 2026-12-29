package gaiax

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Clearing is one Gaia-X Digital Clearing House: its notary and compliance service.
type Clearing struct{ Notary, Compliance string }

// The test instances apply no production rules; their results prove nothing.
var (
	Lab = Clearing{"https://registrationnumber.notary.lab.gaia-x.eu/v2", "https://compliance.lab.gaia-x.eu/v2"}
	// Production has to be chosen on purpose.
	Production = Clearing{"https://registrationnumber.notary.gaia-x.eu/v2", "https://compliance.gaia-x.eu/v2"}
)

var web = &http.Client{Timeout: 2 * time.Minute}

func token(ctx context.Context, method, address, contentType string, body io.Reader) (string, error) {
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vc+jwt")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := web.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	out, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(string(out))
	if res.StatusCode >= 300 {
		return "", fmt.Errorf("%s answered %s: %.2000s", req.URL.Host, res.Status, text)
	}
	if strings.Count(text, ".") != 2 || strings.ContainsAny(text, " \n{<") {
		return "", fmt.Errorf("%s did not answer with a signed credential: %.300s", req.URL.Host, text)
	}
	return text, nil
}

// Number asks the notary to check the registration number against the official
// register and sign the result.
func (g Clearing) Number(ctx context.Context, c Config) (string, error) {
	q := url.Values{"vcId": {c.URL(NumberFile)}, "subjectId": {c.URL(NumberFile) + "#cs"}}
	return token(ctx, http.MethodGet, g.Notary+"/registration-numbers/"+c.Company.NumberType+"/"+url.PathEscape(c.Company.Number)+"?"+q.Encode(), "", nil)
}

// Comply submits the presentation for Standard Compliance.
func (g Clearing) Comply(ctx context.Context, c Config, presentation string) (string, error) {
	q := url.Values{"vcid": {c.URL(ComplianceFile)}}
	return token(ctx, http.MethodPost, g.Compliance+"/api/credential-offers/standard-compliance?"+q.Encode(), "application/vp+jwt", strings.NewReader(presentation))
}
