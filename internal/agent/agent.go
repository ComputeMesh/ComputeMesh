// Package agent is the provider side: heartbeat, claim, run, report.
package agent

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"computemesh/internal/api"
	"computemesh/internal/firewall"
	"computemesh/internal/runtime"
	"computemesh/internal/s3"
	"computemesh/internal/scheduler"
)

type Agent struct {
	// ModelCache is the most disk, in bytes, kept models may use; 0 means 30 GB.
	ModelCache int64
	// Idle is called between jobs, when it is safe to restart.
	Idle   func()
	images atomic.Pointer[[]string]
	worked bool // the last Once had a job
	// GPU describes the cards offered; nil where there are none.
	GPU *GPU
	// StorageHosts may be private addresses that customers' links point at.
	StorageHosts []string
	StorageTLS   *tls.Config // nil uses the system's certificates
	Server       string
	ID           int64
	Token        string
	Home         string // holds scratch dirs and the pause file
	Runtime      runtime.Runtime
	Interval     time.Duration
	Schedule     string // "22-7" means 22:00 to 07:00; empty means always

	// CheckImage runs the machine's check of itself; "" is no check.
	CheckImage string
	testDue    atomic.Bool // the server wants that check

	offline atomic.Bool
	unclean atomic.Bool // files of a finished job could not be deleted
	network network
	// Places are tried when the owner checks the network; none in tests.
	Places []Place
	links  links
	door   door
	wires  atomic.Bool  // jobs here can get a closed network
	ping   atomic.Int64 // last heartbeat's round trip, ms
	probes probes
	recent recent
	load   load
	// Where the cloud provider says this machine is; "" elsewhere.
	CloudRegion string
}

// InSchedule reports whether hour falls inside a "from-to" window.
func InSchedule(s string, hour int) bool {
	if s == "" {
		return true
	}
	a, b, ok := strings.Cut(s, "-")
	from, e1 := strconv.Atoi(a)
	to, e2 := strconv.Atoi(b)
	if !ok || e1 != nil || e2 != nil {
		return false // fail closed: never run on a schedule we cannot read
	}
	if from <= to {
		return hour >= from && hour < to
	}
	return hour >= from || hour < to
}

// Paused is true after the owner runs "mesh pause".
func (a *Agent) Paused() bool {
	_, err := os.Stat(filepath.Join(a.Home, "paused"))
	return !errors.Is(err, os.ErrNotExist)
}

// HTTP carries all the agent's traffic with the server.
var HTTP = &http.Client{Timeout: 2 * time.Minute}

// Secure makes HTTP use this TLS setup.
func Secure(conf *tls.Config) {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = conf
	HTTP.Transport = t
}

// Heartbeats and other small requests give up early, so that a connection that
// died silently is replaced before the machine is shown as offline for long.
const controlTimeout = 15 * time.Second

// Transfers and results are retried this often, to ride out a network drop.
var retryWaits = []time.Duration{2 * time.Second, 5 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute}

var errOffline = errors.New("offline")

// retry runs f again while it fails for a reason that may pass: the network or
// a server error, not a refusal.
func retry(ctx context.Context, f func() (int, error)) error {
	for i := 0; ; i++ {
		status, err := f()
		if err == nil || (status >= 300 && status < 500) || i == len(retryWaits) {
			return err
		}
		log.Printf("%v; trying again in %s", err, retryWaits[i])
		select {
		case <-ctx.Done():
			return err
		case <-time.After(retryWaits[i]):
		}
	}
}

func (a *Agent) post(ctx context.Context, path string, in, out any) (int, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, controlTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", a.Server+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+a.Token)
	res, err := HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return res.StatusCode, ErrRemoved
	}
	if res.StatusCode >= 300 {
		return res.StatusCode, fmt.Errorf("%s: %s", path, res.Status)
	}
	if out != nil && res.StatusCode == http.StatusOK {
		err = json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode, err
}

// ErrRemoved means the server no longer accepts this machine.
var ErrRemoved = errors.New("this machine was removed from ComputeMesh")

// SetImages says which ready-made job images are here. Without it they are not known.
func (a *Agent) SetImages(images []string) { a.images.Store(&images) }

func (a *Agent) heartbeat(ctx context.Context) error {
	ips, sshd := a.network.look(ctx)
	start := time.Now()
	var out struct {
		Probe []api.Probe `json:"probe"`
		Test  bool        `json:"test"`  // the machine is to check itself when it is free
		Check int         `json:"check"` // a port the owner wants tried from outside; 0: none
		// The owner wants to know whether the group's machines reach each other.
		Link *api.LinkOrder `json:"link"`
	}
	if _, err := a.post(ctx, fmt.Sprintf("/v1/nodes/%d/heartbeat", a.ID), map[string]any{"paused": a.Paused() || a.unclean.Load(), "images": a.images.Load(), "ping_ms": a.ping.Load(), "probes": a.probes.take(), "cloud": a.CloudRegion, "confidential_hw": ConfidentialHardware(), "gpu": a.GPU, "volumes": a.mounts(), "ssh": a.shells(), "web": a.webs(), "firewall": true, "finishes": true, "wires": a.wires.Load(), "public_ips": ips, "host_ssh": sshd, "load": a.load.ready.Swap(nil)}, &out); err != nil && !errors.Is(err, io.EOF) { // EOF: an older server answers with nothing
		if errors.Is(err, ErrRemoved) {
			return err
		}
		// Say it once, not every few seconds for as long as it lasts.
		if ctx.Err() == nil && !a.offline.Swap(true) {
			log.Printf("lost the connection to the server, retrying: %v", err)
		}
		return errOffline
	}
	// Reported with the next one.
	a.ping.Store(a.recent.add(max(1, time.Since(start).Milliseconds())))
	a.probes.measure(ctx, out.Probe)
	a.sample(ctx)
	a.testDue.Store(out.Test)
	if out.Check > 0 {
		a.answer(ctx, out.Check)
	}
	a.link(ctx, out.Link)
	if a.offline.Swap(false) {
		log.Print("connected to the server again")
	}
	return nil
}

// Run loops until ctx is cancelled, or returns ErrRemoved.
func (a *Agent) Run(ctx context.Context) error {
	a.sweep(ctx)
	for ctx.Err() == nil {
		a.worked = false
		err := a.heartbeat(ctx)
		if err == nil && a.spotless() && !a.Paused() && InSchedule(a.Schedule, time.Now().Hour()) {
			err = a.Once(ctx)
			if err == nil && a.testDue.Swap(false) && ctx.Err() == nil && !a.Paused() {
				err = a.test(ctx)
			}
		}
		if err == nil && a.Idle != nil {
			a.Idle()
		}
		if errors.Is(err, ErrRemoved) {
			a.erase()
			return err
		}
		if err != nil && !errors.Is(err, errOffline) {
			log.Print(err)
		}
		if err == nil && a.worked {
			continue // more may be waiting
		}
		select {
		case <-ctx.Done():
		case <-time.After(a.Interval):
		}
	}
	return nil
}

// warner is a runtime that can tell a running job it will be stopped soon.
type warner interface {
	Warn(ctx context.Context, name string) error
}

// mounts reports whether this machine can give a job a volume: containers only.
func (a *Agent) mounts() bool {
	v, ok := a.Runtime.(interface{ Volumes() bool })
	return ok && v.Volumes()
}

func (a *Agent) shells() bool {
	_, ok := a.Runtime.(sheller)
	return ok
}

func (a *Agent) webs() bool {
	_, ok := a.Runtime.(connecter)
	return ok
}

// openPod opens the machine's port for a pod: SSH if the job has a key, and its
// web app. stop closes it.
func (a *Agent) openPod(ctx context.Context, c api.ClaimResponse, name string, gate *firewall.Gate) (stop func(), err error) {
	key, err := hostKey(filepath.Join(a.Home, "ssh_host_key"))
	if err != nil {
		return nil, err
	}
	var p *pod
	if c.Job.SSHKey != "" {
		box, ok := a.Runtime.(sheller)
		if !ok {
			return nil, errors.New("pods are not supported on this kind of machine")
		}
		if p, err = newPod(box, name, c.Job.SSHKey, key); err != nil {
			return nil, err
		}
	}
	box, ok := a.Runtime.(connecter)
	if c.Job.WebPort > 0 && (!ok || c.WebHost == "") {
		return nil, errors.New("web apps are not supported here")
	}
	if c.SSHPort == 0 {
		return nil, errors.New("this machine has no SSH port set")
	}
	// A check of the port, which takes seconds, may be using it.
	for i := 0; a.network.answering.Load() && i < 250 && ctx.Err() == nil; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	l, err := net.Listen("tcp", ":"+strconv.Itoa(c.SSHPort))
	if err != nil {
		return nil, fmt.Errorf("the machine's SSH port could not be opened: %w", err)
	}
	l = gate.Listen(l) // before SSH and web, which only see who may connect
	serving, cancel := context.WithCancel(ctx)
	stop = func() { cancel(); l.Close() }
	shells := l
	if c.Job.WebPort > 0 {
		var browsers net.Listener
		shells, browsers = split(serving, l)
		go a.openWeb(serving, box, c, name, browsers)
	}
	if p != nil {
		go p.listen(serving, shells)
	} else {
		go refuse(shells)
	}
	said := map[string]string{"host_key": string(ssh.MarshalAuthorizedKey(key.PublicKey()))}
	if err := retry(ctx, func() (int, error) { return a.post(ctx, fmt.Sprintf("/v1/leases/%d/ssh", c.ID), said, nil) }); err != nil {
		stop()
		return nil, err
	}
	return stop, nil
}

// refuse closes connections nobody is there for.
func refuse(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		c.Close()
	}
}

// Once claims and runs at most one job.
func (a *Agent) Once(ctx context.Context) error {
	var c api.ClaimResponse
	a.worked = false
	status, err := a.post(ctx, fmt.Sprintf("/v1/nodes/%d/claim", a.ID), struct{}{}, &c)
	if err != nil || status == http.StatusNoContent {
		return err
	}
	a.worked = true
	lease := fmt.Sprintf("/v1/leases/%d", c.ID)
	gate, err := firewall.New(c.Job.AllowIPs)
	if err != nil { // never open a port without knowing for whom
		return errors.Join(err, retry(ctx, func() (int, error) { return a.post(ctx, lease+"/release", struct{}{}, nil) }))
	}

	say := &orders{gate: gate}
	runCtx, stop := context.WithCancel(ctx) // execute keeps the time limit
	defer stop()
	ownerStop, lost, removed := make(chan struct{}), make(chan struct{}), make(chan struct{})
	warned := false
	done := make(chan struct{})
	finished := make(chan struct{})
	// Renew the lease while working and watch for "stop now".
	go func() {
		defer close(finished)
		tick := time.NewTicker(a.Interval)
		defer tick.Stop()
		for {
			if a.Paused() {
				close(ownerStop)
				stop()
				return
			}
			err := a.heartbeat(ctx)
			if errors.Is(err, errOffline) {
				err = nil // still try to renew: the lease decides
			}
			var status int
			var notice struct {
				At *time.Time `json:"reclaim_at"`
				// Who may connect; nil from an older server.
				Allow *[]string `json:"allow_ips"`
				// Seconds until At, so this machine's clock need not be right.
				EndsIn *float64 `json:"ends_in"`
				Finish bool     `json:"finish"` // the consumer ends the job, and keeps its files
				// Only for a job of more than a day.
				VolumePut string `json:"volume_put"`
				OutputURL string `json:"output_url"`
			}
			if err == nil {
				status, err = a.post(ctx, lease+"/renew", map[string]any{"blocked": gate.Blocked()}, &notice)
				if errors.Is(err, io.EOF) { // nothing to say
					err = nil
				}
			}
			if err == nil && status < 300 {
				say.hear(notice.EndsIn, notice.Finish)
				say.relink(notice.VolumePut, notice.OutputURL)
				warned = warned && notice.At != nil
			}
			if err == nil && notice.Allow != nil {
				if gerr := gate.Set(*notice.Allow); gerr != nil {
					log.Print(gerr)
				}
			}
			if w, ok := a.Runtime.(warner); ok && notice.At != nil && !warned {
				if werr := w.Warn(ctx, fmt.Sprintf("mesh-lease-%d", c.ID)); werr != nil {
					log.Printf("could not warn the job: %v", werr) // try again next time
				} else {
					warned = true
					log.Printf("warned the job: this machine is taken back at %s", notice.At.Local().Format(time.TimeOnly))
				}
			}
			if errors.Is(err, ErrRemoved) {
				close(removed)
				stop() // kills the running job
				return
			}
			if status == http.StatusConflict {
				close(lost)
				stop()
				return
			} else if err != nil {
				log.Print(err)
			}
			select {
			case <-done:
				return
			case <-tick.C:
			}
		}
	}()

	start := time.Now()
	logs, runErr := a.execute(runCtx, c, say)
	seconds := time.Since(start).Seconds()
	close(done)
	<-finished

	report := context.WithoutCancel(ctx)
	select {
	case <-removed:
		return ErrRemoved
	case <-lost:
		return nil // cancelled or reassigned: nothing to report
	case <-ownerStop:
		return retry(ctx, func() (int, error) { return a.post(report, lease+"/release", struct{}{}, nil) })
	default:
	}
	if ctx.Err() != nil { // agent shutting down
		_, err = a.post(report, lease+"/release", struct{}{}, nil)
		return err
	}
	if runErr != nil {
		logs += "\nagent: " + runErr.Error()
	}
	// Not asked for, so they stay on this machine and are gone with the job.
	if c.NoLogs {
		logs = ""
	}
	var theirs runtime.Failed // the job's own program is to blame
	result := scheduler.Result{Success: runErr == nil, Ran: errors.As(runErr, &theirs), Seconds: seconds, Logs: logs}
	return retry(ctx, func() (int, error) { return a.post(report, lease+"/complete", result, nil) })
}

// execute downloads the input, runs the job, uploads the output and deletes scratch.
var clusterAddress = regexp.MustCompile(`server: https://(127\.0\.0\.1:\d+)`)

func (a *Agent) execute(ctx context.Context, c api.ClaimResponse, say *orders) (string, error) {
	whole := ctx // goes on past the job's time limit, to save its files
	ctx, expire := context.WithTimeout(ctx, time.Duration(c.Job.TimeoutS)*time.Second)
	defer expire()
	scratch := filepath.Join(a.Home, "scratch", fmt.Sprintf("lease-%d", c.ID))
	in, out := filepath.Join(scratch, "in"), filepath.Join(scratch, "out")
	defer a.clean(scratch)
	for _, d := range []string{in, out} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return "", err
		}
	}
	// The job runs as an unprivileged user; scratch's parent stays private to the owner.
	if err := os.Chmod(out, 0o777); err != nil {
		return "", err
	}
	input := filepath.Join(in, "input")
	// A customer's storage may hold far more than an upload, up to the job's disk limit.
	in100, most := int64(0), int64(0)
	if external(c.InputURL) {
		in100 = min(int64(c.Job.DiskMB)<<20, maxExternal)
	}
	if external(c.OutputURL) {
		most = min(int64(c.Job.DiskMB)<<20, maxExternal)
	}
	if err := retry(ctx, func() (int, error) { return a.download(ctx, c.InputURL, input, in100) }); err != nil {
		return "", err
	}
	reaching, stopReaching := context.WithCancel(ctx)
	defer stopReaching()
	spec := runtime.Spec{
		Name: fmt.Sprintf("mesh-lease-%d", c.ID), Image: c.Job.Image, Command: c.Job.Command, Env: c.Job.Env,
		CPU: c.Job.CPU, MemMB: c.Job.MemMB, DiskMB: c.Job.DiskMB, GPUs: c.Job.GPUs, InDir: in, OutDir: out, MaxResult: most, Network: c.Job.Network, Cluster: c.Job.Cluster,
		Serve: c.Job.Endpoint > 0,
		Ready: func(kubeconfig string) error {
			if at := clusterAddress.FindStringSubmatch(kubeconfig); at != nil {
				go a.reachCluster(reaching, c.ID, at[1])
			}
			return retry(ctx, func() (int, error) {
				return a.post(ctx, fmt.Sprintf("/v1/leases/%d/kubeconfig", c.ID), map[string]string{"kubeconfig": kubeconfig}, nil)
			})
		},
	}
	if c.Job.Confidential {
		spec.Unlock = func(ctx context.Context, evidence []byte) ([]byte, error) { return a.jobKey(ctx, c.ID, evidence) }
	}
	if c.Job.ModelObject != "" {
		dir, file, err := a.model(ctx, c, scratch)
		if err != nil {
			return "", fmt.Errorf("model: %w", err)
		}
		spec.ModelDir, spec.ModelFile = dir, file
	}
	if c.Job.Pod() {
		stop, err := a.openPod(ctx, c, spec.Name, say.gate)
		if err != nil {
			return "", err
		}
		defer stop()
		spec.Serve, spec.Web = true, c.Job.WebPort > 0 // a scratch /tmp, and a way to the app
	}
	if c.Job.Nodes > 1 {
		leave, err := a.joinTeam(ctx, c, scratch, &spec)
		if err != nil {
			return "", err
		}
		defer leave()
	}
	if c.Job.Endpoint > 0 {
		box, ok := a.Runtime.(execer)
		if !ok {
			return "", errors.New("endpoints are not supported on this kind of machine")
		}
		serving, stop := context.WithCancel(ctx)
		defer stop()
		go a.serve(serving, box, c.ID, spec.Name, c.Job.Endpoint)
	}
	var archive string
	most5 := min(int64(c.Job.DiskMB)<<20, maxExternal)
	if c.Job.Volume != "" {
		if !a.mounts() || c.VolumeGet == "" {
			return "", errors.New("the job's volume is not available")
		}
		spec.VolumeDir, archive = filepath.Join(scratch, "volume"), filepath.Join(scratch, "volume.tar.gz")
		if err := os.Mkdir(spec.VolumeDir, 0o755); err != nil {
			return "", err
		}
		if err := os.Chmod(spec.VolumeDir, 0o777); err != nil {
			return "", err
		}
		missing := false
		err := retry(ctx, func() (int, error) {
			status, err := a.download(ctx, c.VolumeGet, archive, most5)
			// The first job of a volume finds nothing.
			if status == http.StatusNotFound {
				missing, err = true, nil
			}
			return status, err
		})
		if err == nil && !missing {
			err = unpackVolume(archive, spec.VolumeDir, most5)
		}
		if err != nil {
			return "", fmt.Errorf("volume: %w", err)
		}
	}
	running, stopDisk := a.limitDisk(ctx, int64(c.Job.DiskMB)<<20, out, spec.VolumeDir)
	go say.follow(running, spec.VolumeDir, stopDisk)
	logs, err := a.Runtime.Run(running, spec)
	why := context.Cause(running)
	stopDisk(nil)
	c = say.fresh(c)
	saving, saved := context.WithDeadline(whole, later(ctx, saveAtMost))
	defer saved()
	if errors.Is(why, errTakenBack) {
		// The job goes on elsewhere, so its files must be there first.
		return logs, errors.Join(why, a.saveVolume(saving, c, spec.VolumeDir, archive, most5))
	}
	if errors.Is(why, errFinished) {
		err = nil
	}
	if errors.Is(why, errDiskFull) || errors.Is(why, errHostDisk) {
		if errors.Is(why, errDiskFull) {
			why = runtime.Failed{Err: why}
		}
		return logs, why
	}
	var theirs runtime.Failed
	if err != nil && !errors.As(err, &theirs) && !(errors.Is(ctx.Err(), context.DeadlineExceeded) && (c.Job.Endpoint > 0 || c.Job.Pod())) {
		return logs, err // the machine's trouble: the job never ran, or not to its end
	}
	// An endpoint or a pod is meant to run until its time is up, or until it is told to end.
	served := (c.Job.Endpoint > 0 || c.Job.Pod()) && (errors.Is(why, errFinished) || errors.Is(ctx.Err(), context.DeadlineExceeded))
	if err = a.finish(saving, c, spec.VolumeDir, archive, out, most, most5, served, err); err != nil && !errors.As(err, &theirs) && !errors.Is(err, errNotDelivered) {
		// The program has run, so what goes wrong now does not make it free: the
		// customer controls their own storage and what the program writes.
		err = runtime.Failed{Err: err}
	}
	return logs, err
}

// errNotDelivered is a good result that did not reach the ComputeMesh server,
// which is not the customer's fault.
var errNotDelivered = errors.New("the result could not be sent to the server")

// finish saves a job's volume and result. err is how its program ended.
func (a *Agent) finish(ctx context.Context, c api.ClaimResponse, volume, archive, out string, most, most5 int64, served bool, err error) error {
	if serr := a.saveVolume(ctx, c, volume, archive, most5); serr != nil {
		return serr
	}
	if served {
		return nil
	}
	if err != nil {
		return err
	}
	if c.Job.Endpoint > 0 {
		return errors.New("the model server stopped on its own")
	}
	// A cluster ends when its time does, so what is left to send cannot be bound by it.
	if c.Job.Cluster {
		ctx = context.WithoutCancel(ctx)
	}
	// No address: the server keeps no data and the job named no place for a result.
	if c.OutputURL == "" {
		return nil
	}
	a.open(out)
	err = retry(ctx, func() (int, error) { return a.upload(ctx, c.OutputURL, filepath.Join(out, "result"), most) })
	if err != nil && !external(c.OutputURL) && !errors.Is(err, errBadResult) {
		return fmt.Errorf("%w: %w", errNotDelivered, err)
	}
	return err
}

// download stores the input. limit caps its size in bytes; 0 means no cap here.
func (a *Agent) download(ctx context.Context, link, path string, limit int64) (int, error) {
	client, full := a.client(link)
	req, err := http.NewRequestWithContext(ctx, "GET", full, nil)
	if err != nil {
		return 0, err
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, quiet(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return res.StatusCode, fmt.Errorf("download input: %s", res.Status)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, err
	}
	if limit > 0 {
		var n int64
		if n, err = io.Copy(f, io.LimitReader(res.Body, limit+1)); err == nil && n > limit {
			// Trying again cannot help.
			err, res.StatusCode = errors.New("the input is larger than the job's disk limit"), http.StatusRequestEntityTooLarge
			f.Close()
			return res.StatusCode, err
		}
	} else {
		_, err = io.Copy(f, res.Body)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return 0, err
}

var errBadResult = errors.New("/out/result must be a regular file")

func (a *Agent) upload(ctx context.Context, link, path string, limit int64) (int, error) {
	if limit == 0 {
		limit = 100 << 20
	}
	// The job controls this path: a symlink could point at any file on the host.
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		// Writing a result is optional: return an empty one.
		if err = os.WriteFile(path, nil, 0o600); err == nil {
			info, err = os.Lstat(path)
		}
	}
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return http.StatusBadRequest, fmt.Errorf("%w under %d MB", errBadResult, limit>>20)
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	client, full := a.client(link)
	req, err := http.NewRequestWithContext(ctx, "PUT", full, f)
	if err != nil {
		return 0, err
	}
	req.ContentLength = info.Size()
	if k, v := s3.UploadHeader(full); k != "" && external(link) {
		req.Header.Set(k, v)
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, quiet(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return res.StatusCode, fmt.Errorf("upload output: %s", res.Status)
	}
	return res.StatusCode, nil
}
