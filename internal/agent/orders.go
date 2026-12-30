package agent

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sync"
	"time"

	"computemesh/internal/api"
	"computemesh/internal/firewall"
)

var (
	errTakenBack = errors.New("the machine's provider takes it back. The job goes on elsewhere")
	errFinished  = errors.New("ended by its owner")
)

const (
	// A volume is saved in the last part of the countdown. The more it holds, the
	// earlier the job is stopped, so that the copy arrives in time.
	saveLeast  = 20 * time.Second
	saveMost   = 75 * time.Second
	saveSpeed  = 10 << 20 // bytes a second, a guess on the careful side
	saveAtMost = 10 * time.Minute
)

// orders is what the server says about a job while it runs.
type orders struct {
	gate *firewall.Gate

	mu     sync.Mutex
	ends   time.Time // when the machine is taken away; zero if it is not
	finish bool
	// Newer links for a job that outlives those it started with; "" if none.
	volumePut, outputURL string
}

// fresh puts the newest links in place of the first ones.
func (o *orders) fresh(c api.ClaimResponse) api.ClaimResponse {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.volumePut != "" {
		c.VolumePut = o.volumePut
	}
	if o.outputURL != "" {
		c.OutputURL = o.outputURL
	}
	return c
}

func (o *orders) relink(volumePut, outputURL string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.volumePut, o.outputURL = volumePut, outputURL
}

func (o *orders) hear(endsIn *float64, finish bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ends = time.Time{}
	if endsIn != nil {
		o.ends = time.Now().Add(time.Duration(*endsIn * float64(time.Second)))
	}
	o.finish = finish
}

// follow stops a running job when it is told to end, or in time to save its
// volume before the machine is taken away. A job without a volume may use the
// countdown to its last second.
func (o *orders) follow(ctx context.Context, volume string, stop context.CancelCauseFunc) {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	needs := saveMost
	for measured := false; ; {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		o.mu.Lock()
		ends, finish := o.ends, o.finish
		o.mu.Unlock()
		if finish {
			stop(errFinished)
			return
		}
		if ends.IsZero() || volume == "" {
			continue
		}
		if !measured {
			measured, needs = true, saveTime(volume)
		}
		if time.Until(ends) < needs {
			stop(errTakenBack)
			return
		}
	}
}

// saveTime is how long saving a volume may take.
func saveTime(volume string) time.Duration {
	size, err := used(volume)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return saveMost // its files are closed to the agent until the job ends
	}
	return min(saveMost, saveLeast+time.Duration(size/saveSpeed)*time.Second)
}

// later is a context's deadline, or this long from now if that is later.
func later(ctx context.Context, least time.Duration) time.Time {
	at := time.Now().Add(least)
	if d, ok := ctx.Deadline(); ok && d.After(at) {
		return d
	}
	return at
}

// saveVolume copies a job's volume back to the customer's storage. It does so
// however the job ended, but only while this machine holds the job: after that,
// another one may be using the volume, and ctx has ended.
func (a *Agent) saveVolume(ctx context.Context, c api.ClaimResponse, volume, archive string, most int64) error {
	if archive == "" {
		return nil
	}
	err := ctx.Err()
	if err == nil {
		a.open(volume)
		err = packVolume(volume, archive, most)
	}
	if err == nil {
		err = retry(ctx, func() (int, error) { return a.upload(ctx, c.VolumePut, archive, most) })
	}
	if err != nil {
		return fmt.Errorf("the volume was not saved: %w", err)
	}
	return nil
}
