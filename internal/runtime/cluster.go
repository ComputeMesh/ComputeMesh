package runtime

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	goruntime "runtime"
	"strings"
	"time"
)

// The k3s release each cluster runs, with its published checksums.
const k3sVersion = "v1.37.4+k3s1"

var k3sBuild = map[string][2]string{ // file name, sha256
	"amd64": {"k3s", "ad6b0a993104a25431e33689048daa021c446e0dbe084da22ab3efe4cea65107"},
	"arm64": {"k3s-arm64", "01b36617b995c4f796072a711c52eb82631cb7340e0de07884b80ff6125118f0"},
}

// clusterFirewall keeps a rented cluster on the internet and off the owner's
// computer and network. It sits in the mangle table, ahead of anything
// Kubernetes adds, and the renter cannot change it: they get no access to the
// node. Cluster traffic (10.42 and 10.43) and the VM itself stay open.
const clusterFirewall = `set -e
printf 'nameserver 1.1.1.1\nnameserver 8.8.8.8\n' >/etc/mesh-resolv.conf
rm -f /etc/resolv.conf && cp /etc/mesh-resolv.conf /etc/resolv.conf
sysctl -qw net.ipv6.conf.all.disable_ipv6=1 net.ipv6.conf.default.disable_ipv6=1
iptables -t mangle -N MESH
iptables -t mangle -A MESH -m conntrack --ctstate ESTABLISHED,RELATED -j RETURN
iptables -t mangle -A MESH -p udp --dport 67 -j RETURN
iptables -t mangle -A MESH -m addrtype --dst-type LOCAL -j RETURN
for net in 10.42.0.0/16 10.43.0.0/16 127.0.0.0/8; do iptables -t mangle -A MESH -d $net -j RETURN; done
for net in 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 169.254.0.0/16 100.64.0.0/10 224.0.0.0/4; do iptables -t mangle -A MESH -d $net -j DROP; done
iptables -t mangle -I OUTPUT -j MESH
iptables -t mangle -I FORWARD -j MESH
`

// The renter is admin of one namespace that refuses privileged pods, host
// networking and host folders.
const clusterTenant = `apiVersion: v1
kind: Namespace
metadata: {name: workspace, labels: {pod-security.kubernetes.io/enforce: baseline}}
---
apiVersion: v1
kind: ServiceAccount
metadata: {name: tenant, namespace: workspace}
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata: {name: tenant, namespace: workspace}
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: ClusterRole, name: admin}
subjects: [{kind: ServiceAccount, name: tenant, namespace: workspace}]
`

func clusterScript() (string, error) {
	b, ok := k3sBuild[goruntime.GOARCH]
	if !ok {
		return "", errors.New("clusters are not available for this processor")
	}
	url := "https://github.com/k3s-io/k3s/releases/download/" + strings.ReplaceAll(k3sVersion, "+", "%2B") + "/" + b[0]
	return clusterFirewall + fmt.Sprintf(`curl -fsSL --retry 3 -o /tmp/k3s '%s'
echo '%s  /tmp/k3s' | sha256sum -c - >/dev/null
install -m 755 /tmp/k3s /usr/local/bin/k3s
systemd-run -q --unit=k3s -p Delegate=yes -p Restart=always /usr/local/bin/k3s server \
  --disable traefik --disable servicelb --tls-san 127.0.0.1 --resolv-conf /etc/mesh-resolv.conf
for i in $(seq 90); do k3s kubectl get nodes 2>/dev/null | grep -qw Ready && break; sleep 2; done
k3s kubectl get nodes | grep -qw Ready
k3s kubectl apply -f - >/dev/null <<'YAML'
%sYAML
`, url, b[1], clusterTenant), nil
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// cluster runs Kubernetes in a VM of its own until ctx ends. Reaching its time
// limit is success. Today the API is reachable from this computer only.
func (v VM) cluster(ctx context.Context, s Spec) (string, error) {
	var log strings.Builder
	step := func(text string) { fmt.Fprintf(&log, "%s %s\n", time.Now().UTC().Format("15:04:05"), text) }
	script, err := clusterScript()
	if err != nil {
		return "", err
	}
	vmType, err := hypervisor(goruntime.GOOS, "/dev/kvm")
	if err != nil {
		return "", err
	}
	port, err := freePort()
	if err != nil {
		return "", err
	}
	// Only the Kubernetes API is forwarded: nothing else the renter starts can
	// open a port on this computer.
	forwards, err := json.Marshal([]map[string]any{
		{"guestIP": "127.0.0.1", "guestPort": 6443, "hostPort": port},
		{"guestIP": "0.0.0.0", "guestPortRange": []int{1, 65535}, "proto": "any", "ignore": true},
	})
	if err != nil {
		return "", err
	}
	template, err := os.CreateTemp("", "mesh-cluster-*.yaml")
	if err != nil {
		return "", err
	}
	defer os.Remove(template.Name())
	_, err = fmt.Fprintf(template, "base: template:default\nportForwards: %s\n", forwards)
	if cerr := template.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	step("creating the VM")
	if err := lima(ctx, nil, io.Discard, "start", "--tty=false", "--name="+s.Name, "--vm-type="+vmType,
		"--mount-none", "--containerd=none", "--cpus", fmt.Sprint(s.CPU), "--memory", vmMemory(s.MemMB-overheadMB),
		"--disk=20", template.Name()); err != nil {
		return log.String(), err
	}
	var out tail
	guest := func(stdin string, stdout io.Writer, args ...string) error {
		return lima(ctx, strings.NewReader(stdin), stdout, append([]string{"shell", "--workdir", "/", s.Name, "sudo"}, args...)...)
	}
	step("installing Kubernetes " + k3sVersion)
	if err := guest(script, &out, "sh", "-s"); err != nil {
		return log.String() + string(out.b), err
	}
	var token, ca strings.Builder
	if err := guest("", &token, "k3s", "kubectl", "create", "token", "tenant", "-n", "workspace", "--duration=25h"); err != nil {
		return log.String(), err
	}
	if err := guest("", &ca, "cat", "/var/lib/rancher/k3s/server/tls/server-ca.crt"); err != nil {
		return log.String(), err
	}
	if s.Ready == nil {
		return log.String(), errors.New("no way to hand over the cluster")
	}
	if err := s.Ready(kubeconfig(port, []byte(ca.String()), strings.TrimSpace(token.String()))); err != nil {
		return log.String(), err
	}
	step("ready")
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	failed := 0
	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				step("time limit reached; cluster deleted")
				return log.String(), nil
			}
			return log.String(), ctx.Err()
		case <-tick.C:
		}
		if err := guest("", io.Discard, "k3s", "kubectl", "get", "--raw", "/readyz"); err == nil {
			failed = 0
		} else if failed++; failed == 4 && ctx.Err() == nil {
			return log.String(), fmt.Errorf("the cluster stopped answering: %w", err)
		}
	}
}

func kubeconfig(port int, ca []byte, token string) string {
	return fmt.Sprintf(`apiVersion: v1
kind: Config
clusters:
- name: computemesh
  cluster:
    server: https://127.0.0.1:%d
    certificate-authority-data: %s
users:
- name: tenant
  user:
    token: %s
contexts:
- name: computemesh
  context: {cluster: computemesh, user: tenant, namespace: workspace}
current-context: computemesh
`, port, base64.StdEncoding.EncodeToString(ca), token)
}
