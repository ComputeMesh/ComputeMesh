package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Kube runs each job as a locked-down pod in one namespace. Pods share the
// node's kernel unless Sandbox is set, so without it use your own code only.
type Kube struct {
	Context string // kubeconfig context; never the implicit one
	Sandbox string // RuntimeClass for job pods, such as "gvisor"
}

const (
	namespace = "computemesh-jobs"
	// inCluster means the agent is a pod using its service account. The import
	// manifest has already made the namespace and network policy.
	inCluster = "in-cluster"
	// helper moves files in and out, so the job image needs no shell.
	helper = helperImage
)

func (k Kube) cmd(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
	all := []string{"--namespace", namespace}
	if k.Context != inCluster {
		all = append(all, "--context", k.Context)
	}
	cmd := exec.CommandContext(ctx, "kubectl", append(all, args...)...)
	cmd.WaitDelay = waitDelay
	var errOut tail
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, &errOut
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("kubectl %s: %w: %s", args[0], err, lastLine(errOut.b))
	}
	return nil
}

const setup = `{"apiVersion":"v1","kind":"List","items":[
{"apiVersion":"v1","kind":"Namespace","metadata":{"name":"computemesh-jobs",
 "labels":{"pod-security.kubernetes.io/enforce":"restricted"}}},
{"apiVersion":"networking.k8s.io/v1","kind":"NetworkPolicy","metadata":{"name":"no-network","namespace":"computemesh-jobs"},
 "spec":{"podSelector":{},"policyTypes":["Ingress","Egress"]}}]}`

// Prepare creates the namespace, blocks its network and removes leftover pods.
// The cluster's network plugin must enforce NetworkPolicy.
func (k Kube) Prepare(ctx context.Context) error {
	if k.Context == "" {
		return errors.New("choose the cluster with -context NAME (see kubectl config get-contexts)")
	}
	if k.Context != inCluster {
		if err := k.cmd(ctx, strings.NewReader(setup), io.Discard, "apply", "-f", "-"); err != nil {
			return err
		}
	}
	return k.cmd(ctx, nil, io.Discard, "delete", "pods", "-l", "app=computemesh", "--ignore-not-found", "--wait=false")
}

// Node is what the biggest node can give a pod.
type Node struct {
	CPU, MemMB, DiskMB int
	Arch               string
}

// Largest reports the node with the most memory.
func (k Kube) Largest(ctx context.Context) (best Node, err error) {
	var out strings.Builder
	if err := k.cmd(ctx, nil, &out, "get", "nodes", "-o", "json"); err != nil {
		return best, err
	}
	var list struct {
		Items []struct {
			Status struct {
				Allocatable map[string]string
				NodeInfo    struct{ Architecture string }
			}
		}
	}
	if err := json.Unmarshal([]byte(out.String()), &list); err != nil {
		return best, err
	}
	for _, n := range list.Items {
		a := n.Status.Allocatable
		node := Node{CPU: int(quantity(a["cpu"])), MemMB: int(quantity(a["memory"]) / (1 << 20)),
			DiskMB: int(quantity(a["ephemeral-storage"]) / (1 << 20)), Arch: n.Status.NodeInfo.Architecture}
		if node.MemMB > best.MemMB {
			best = node
		}
	}
	if best.MemMB == 0 {
		return best, errors.New("the cluster has no usable node")
	}
	return best, nil
}

// quantity reads the Kubernetes numbers nodes report, such as "8", "7900m" or "16Gi".
func quantity(s string) float64 {
	scale := 1.0
	for suffix, v := range map[string]float64{"Ki": 1 << 10, "Mi": 1 << 20, "Gi": 1 << 30, "Ti": 1 << 40,
		"k": 1e3, "M": 1e6, "G": 1e9, "m": 1e-3} {
		if rest, ok := strings.CutSuffix(s, suffix); ok {
			s, scale = rest, v
			break
		}
	}
	n, _ := strconv.ParseFloat(s, 64)
	return n * scale
}

type obj = map[string]any

func pod(s Spec, sandbox string) obj {
	locked := obj{"allowPrivilegeEscalation": false, "readOnlyRootFilesystem": true,
		"capabilities": obj{"drop": []string{"ALL"}}}
	// Jobs reserve little CPU and use what is idle, up to the limit, so they fit
	// on a busy cluster and give way to the owner's own workloads. Memory cannot
	// be taken back, so all of it is reserved.
	limits := func(cpu, mem string) obj {
		return obj{"limits": obj{"cpu": cpu, "memory": mem}, "requests": obj{"cpu": "10m", "memory": mem}}
	}
	mount := func(name string, readOnly bool) obj {
		return obj{"name": name, "mountPath": "/" + name, "readOnly": readOnly}
	}
	// Kubernetes expands $(VAR) unless the dollar is doubled.
	literal := func(v string) string { return strings.ReplaceAll(v, "$", "$$") }
	env := []obj{}
	for _, e := range s.Env {
		name, value, _ := strings.Cut(e, "=")
		env = append(env, obj{"name": name, "value": literal(value)})
	}
	args := []string{}
	start := "args" // for the image's own start program, unless the job brings a shell script
	if shell(s.Command) {
		start = "command"
	}
	for _, a := range s.Command {
		args = append(args, literal(a))
	}
	small := limits("100m", "32Mi")
	volume := func(name string) obj { return obj{"name": name, "emptyDir": obj{"sizeLimit": "110Mi"}} }
	p := obj{"apiVersion": "v1", "kind": "Pod",
		"metadata": obj{"name": s.Name, "labels": obj{"app": "computemesh"}},
		"spec": obj{
			"restartPolicy": "Never", "automountServiceAccountToken": false, "enableServiceLinks": false,
			"securityContext": obj{"runAsNonRoot": true, "runAsUser": 65534, "runAsGroup": 65534, "fsGroup": 65534,
				"seccompProfile": obj{"type": "RuntimeDefault"}},
			"volumes": []obj{volume("in"), volume("out")},
			"initContainers": []obj{{"name": "load", "image": helper, "securityContext": locked, "resources": small,
				"command":      []string{"sh", "-c", "until test -f /in/.ready; do sleep 0.2; done; rm /in/.ready"},
				"volumeMounts": []obj{mount("in", false)}}},
			"containers": []obj{
				{"name": "job", "image": s.Image, start: args, "env": env, "securityContext": locked,
					"resources":    limits(strconv.Itoa(s.CPU), fmt.Sprintf("%dMi", s.MemMB)),
					"volumeMounts": []obj{mount("in", true), mount("out", false)}},
				{"name": "collect", "image": helper, "securityContext": locked, "resources": small,
					"command": []string{"sleep", "90000"}, "volumeMounts": []obj{mount("out", true)}},
			},
		}}
	if sandbox != "" {
		p["spec"].(obj)["runtimeClassName"] = sandbox
	}
	return p
}

// probe runs inside the sandbox. It succeeds only under gVisor, and only if the
// pod can reach neither the cluster's API nor the internet.
const probe = `sleep 5
uname -r | grep -q gvisor || dmesg 2>/dev/null | grep -q gVisor || { echo "the pod is not running under gVisor"; exit 1; }
for target in "$KUBERNETES_SERVICE_HOST 443" "1.1.1.1 443"; do
  if nc -w 4 $target </dev/null; then echo "a job pod reached $target: the network plugin does not enforce NetworkPolicy"; exit 1; fi
done`

// Verify checks that job pods really are sandboxed and cut off from the network,
// which is what lets other companies use the cluster.
func (k Kube) Verify(ctx context.Context) error {
	if k.Sandbox == "" {
		return errors.New("no sandbox chosen")
	}
	const name = "computemesh-probe"
	p := pod(Spec{Name: name, Image: helper, CPU: 1, MemMB: 64}, k.Sandbox)
	spec := p["spec"].(obj)
	job := spec["containers"].([]obj)[0]
	job["command"] = []string{"sh", "-c", probe}
	delete(job, "args")
	delete(spec, "initContainers")
	spec["containers"] = []obj{job}
	manifest, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_ = k.cmd(ctx, nil, io.Discard, "delete", "pod", name, "--ignore-not-found")
	defer func() { _ = k.Stop(context.Background(), name) }()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	if err := k.cmd(ctx, strings.NewReader(string(manifest)), io.Discard, "apply", "-f", "-"); err != nil {
		return err
	}
	code := -1
	if err := k.wait(ctx, name, func(p podStatus) bool {
		t := find(p.Status.ContainerStatuses, "job").State.Terminated
		if t != nil {
			code = t.ExitCode
		}
		return t != nil
	}); err != nil {
		return err
	}
	if code == 0 {
		return nil
	}
	var out tail
	_ = k.cmd(ctx, nil, &out, "logs", name, "-c", "job")
	return errors.New(lastLine(out.b))
}

type podStatus struct {
	Status struct {
		Phase, Reason         string
		Conditions            []struct{ Type, Status, Reason, Message string }
		InitContainerStatuses []containerStatus
		ContainerStatuses     []containerStatus
	}
}

type containerStatus struct {
	Name  string
	State struct {
		Running    *struct{}
		Waiting    *struct{ Reason, Message string }
		Terminated *struct {
			ExitCode int
			Reason   string
		}
	}
}

// wait polls until done says so, and fails fast on images that cannot start.
func (k Kube) wait(ctx context.Context, name string, done func(podStatus) bool) error {
	for started := time.Now(); ; {
		var out strings.Builder
		if err := k.cmd(ctx, nil, &out, "get", "pod", name, "-o", "json"); err != nil {
			return err
		}
		var p podStatus
		if err := json.Unmarshal([]byte(out.String()), &p); err != nil {
			return err
		}
		if done(p) {
			return nil
		}
		for _, c := range append(p.Status.InitContainerStatuses, p.Status.ContainerStatuses...) {
			if w := c.State.Waiting; w != nil {
				switch w.Reason {
				case "ErrImagePull", "ImagePullBackOff", "InvalidImageName", "CreateContainerConfigError", "CreateContainerError", "RunContainerError":
					return fmt.Errorf("%s: %s: %s", c.Name, w.Reason, w.Message)
				}
			}
		}
		for _, c := range p.Status.Conditions {
			if c.Reason == "Unschedulable" && time.Since(started) > time.Minute {
				return fmt.Errorf("the cluster has no room for this job: %s", c.Message)
			}
		}
		if p.Status.Phase == "Failed" {
			return fmt.Errorf("pod failed: %s", p.Status.Reason)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func find(list []containerStatus, name string) containerStatus {
	for _, c := range list {
		if c.Name == name {
			return c
		}
	}
	return containerStatus{}
}

func (k Kube) Run(ctx context.Context, s Spec) (string, error) {
	if s.Network {
		return "", errors.New("CI builds are not supported on Kubernetes yet")
	}
	if s.GPUs > 0 {
		return "", errors.New("the Kubernetes runtime has no GPU access yet")
	}
	// Deleting uses its own context so cancelled jobs are still cleaned up.
	defer func() { _ = k.Stop(context.Background(), s.Name) }()
	manifest, err := json.Marshal(pod(s, k.Sandbox))
	if err != nil {
		return "", err
	}
	if err := k.cmd(ctx, strings.NewReader(string(manifest)), io.Discard, "apply", "-f", "-"); err != nil {
		return "", err
	}
	if err := k.wait(ctx, s.Name, func(p podStatus) bool {
		return find(p.Status.InitContainerStatuses, "load").State.Running != nil
	}); err != nil {
		return "", err
	}
	input, err := os.Open(filepath.Join(s.InDir, "input"))
	if err != nil {
		return "", err
	}
	defer input.Close()
	if err := k.cmd(ctx, input, io.Discard, "exec", "-i", s.Name, "-c", "load", "--",
		"sh", "-c", "cat > /in/input && touch /in/.ready"); err != nil {
		return "", err
	}
	code, reason, began := 0, "", false
	if err := k.wait(ctx, s.Name, func(p podStatus) bool {
		state := find(p.Status.ContainerStatuses, "job").State
		began = began || state.Running != nil
		t := state.Terminated
		if t != nil {
			code, reason = t.ExitCode, t.Reason
		}
		return t != nil
	}); err != nil {
		if began && ctx.Err() != nil {
			err = Failed{err}
		}
		return "", err
	}
	var out tail
	if err := k.cmd(ctx, nil, &out, "logs", s.Name, "-c", "job", "--limit-bytes=1048576"); err != nil {
		return "", err
	}
	logs := strings.ToValidUTF8(strings.ReplaceAll(string(out.b), "\x00", ""), "?")
	if code != 0 {
		return logs, Failed{fmt.Errorf("job exited with code %d %s", code, reason)}
	}
	f, err := os.Create(filepath.Join(s.OutDir, "result"))
	if err != nil {
		return logs, err
	}
	defer f.Close() // second close below reports write errors
	// No result is fine; anything other than a regular file is refused.
	if err := k.cmd(ctx, nil, &limited{f, maxResult}, "exec", s.Name, "-c", "collect", "--", "sh", "-c",
		"f=/out/result; if test -e $f || test -L $f; then test -f $f && ! test -L $f && cat $f; fi"); err != nil {
		return logs, Failed{fmt.Errorf("/out/result is not usable: %w", err)}
	}
	return logs, f.Close()
}

func (k Kube) Stop(ctx context.Context, name string) error {
	return k.cmd(ctx, nil, io.Discard, "delete", "pod", name, "--ignore-not-found", "--wait=false", "--grace-period=0", "--force")
}

func (k Kube) Stats(ctx context.Context, name string) (Stats, error) {
	var out strings.Builder
	err := k.cmd(ctx, nil, &out, "get", "pod", name, "-o", "jsonpath={.status.phase}")
	return Stats{Running: out.String() == "Running"}, err
}
