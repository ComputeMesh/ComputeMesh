package agent

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"
)

// jobKey passes a confidential virtual machine's evidence to the customer and
// waits for the job's key. The key is encrypted for that virtual machine, so
// this agent cannot use it.
func (a *Agent) jobKey(ctx context.Context, lease int64, evidence []byte) ([]byte, error) {
	at := fmt.Sprintf("/v1/leases/%d", lease)
	if err := retry(ctx, func() (int, error) {
		return a.post(ctx, at+"/evidence", map[string][]byte{"evidence": evidence}, nil)
	}); err != nil {
		return nil, err
	}
	log.Print("waiting for the customer to check this machine")
	for {
		var out struct {
			Key []byte `json:"key"`
		}
		status, err := a.post(ctx, at+"/key", struct{}{}, &out)
		if err == nil && len(out.Key) > 0 {
			return out.Key, nil
		}
		if status == http.StatusConflict {
			return nil, err // the job was cancelled or moved
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(min(a.Interval, 3*time.Second)):
		}
	}
}
