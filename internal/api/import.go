package api

import (
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
)

var (
	importFile  = regexp.MustCompile(`^([a-f0-9]{64})\.yaml$`)
	hostName    = regexp.MustCompile(`^[A-Za-z0-9.\-:\[\]]{1,200}$`)
	digits      = regexp.MustCompile(`^[0-9]{1,9}$`)
	scheduleArg = regexp.MustCompile(`^([01]?[0-9]|2[0-3])-([01]?[0-9]|2[0-3])$`)
)

// kubectl, with the checksums its project publishes.
const (
	kubectlVersion = "v1.36.8"
	kubectlAMD64   = "ce77dd448bc306a1dee7b5913fa805b2dd1d6039340b8032b17be1b1c0c79f4d"
	kubectlARM64   = "3ad73beb978d0457a1f5368c79dd8bbc0b2205bce24ed74c7a14c305bb7b7beb"
)

// agentScript fetches the tools, keeps the agent's identity in a Secret so a
// restarted pod does not need a new token, and starts the agent.
const agentScript = `set -eu
cd /home/agent
arch=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
wget -q -O kubectl https://dl.k8s.io/release/` + kubectlVersion + `/bin/linux/$arch/kubectl
case $arch in amd64) sum=` + kubectlAMD64 + ` ;; *) sum=` + kubectlARM64 + ` ;; esac
echo "$sum  kubectl" | sha256sum -c -
wget -q -O agent "$SERVER/downloads/agent-linux-$arch"
chmod +x agent kubectl
export PATH="$PWD:$PATH"
if kubectl get secret computemesh-identity >/dev/null 2>&1; then
  kubectl get secret computemesh-identity -o 'jsonpath={.data.agent\.json}' | base64 -d > agent.json
  set --
else
  set -- -enroll "$TOKEN"
  (until [ -s agent.json ]; do sleep 2; done; kubectl create secret generic computemesh-identity --from-file=agent.json) &
fi
exec ./agent -server "$SERVER" -runtime k8s -context in-cluster -home "$PWD" $LIMITS "$@"
`

type m = map[string]any

func importList(server, token, limits string) m {
	meta := func(name, namespace string) m {
		v := m{"name": name}
		if namespace != "" {
			v["namespace"] = namespace
		}
		return v
	}
	object := func(api, kind string, metadata, rest m) m {
		o := m{"apiVersion": api, "kind": kind, "metadata": metadata}
		for k, v := range rest {
			o[k] = v
		}
		return o
	}
	rule := func(group, resource string, verbs ...string) m {
		return m{"apiGroups": []string{group}, "resources": []string{resource}, "verbs": verbs}
	}
	const agentNS, jobsNS, rbac, group = "computemesh-agent", "computemesh-jobs", "rbac.authorization.k8s.io/v1", "rbac.authorization.k8s.io"
	who := []m{{"kind": "ServiceAccount", "name": "agent", "namespace": agentNS}}
	ref := func(kind, name string) m { return m{"apiGroup": group, "kind": kind, "name": name} }
	namespace := func(name, level string) m {
		return object("v1", "Namespace", m{"name": name, "labels": m{"pod-security.kubernetes.io/enforce": level}}, nil)
	}
	env := []m{{"name": "SERVER", "value": server}, {"name": "TOKEN", "value": token},
		{"name": "LIMITS", "value": limits}, {"name": "HOME", "value": "/home/agent"}}
	pod := m{
		"serviceAccountName": "agent", "hostname": "kubernetes-cluster",
		"securityContext": m{"runAsNonRoot": true, "runAsUser": 65534, "runAsGroup": 65534, "fsGroup": 65534,
			"seccompProfile": m{"type": "RuntimeDefault"}},
		"containers": []m{{"name": "agent", "image": "alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2", "command": []string{"sh", "-c", agentScript}, "env": env,
			"securityContext": m{"allowPrivilegeEscalation": false, "capabilities": m{"drop": []string{"ALL"}}},
			"resources":       m{"requests": m{"cpu": "50m", "memory": "64Mi"}, "limits": m{"memory": "512Mi"}},
			"volumeMounts":    []m{{"name": "home", "mountPath": "/home/agent"}}}},
		"volumes": []m{{"name": "home", "emptyDir": m{}}},
	}
	labels := m{"app": "computemesh-agent"}
	return m{"apiVersion": "v1", "kind": "List", "items": []m{
		namespace(agentNS, "restricted"),
		namespace(jobsNS, "restricted"),
		// Jobs get no network at all.
		object("networking.k8s.io/v1", "NetworkPolicy", meta("no-network", jobsNS),
			m{"spec": m{"podSelector": m{}, "policyTypes": []string{"Ingress", "Egress"}}}),
		object("v1", "ServiceAccount", meta("agent", agentNS), nil),
		// The agent may manage job pods, keep its identity and read node sizes. Nothing else.
		object(rbac, "Role", meta("computemesh", jobsNS), m{"rules": []m{
			rule("", "pods", "create", "get", "list", "delete", "patch"),
			rule("", "pods/exec", "create", "get"), rule("", "pods/log", "get")}}),
		object(rbac, "RoleBinding", meta("computemesh", jobsNS), m{"subjects": who, "roleRef": ref("Role", "computemesh")}),
		object(rbac, "Role", meta("identity", agentNS), m{"rules": []m{rule("", "secrets", "get", "create")}}),
		object(rbac, "RoleBinding", meta("identity", agentNS), m{"subjects": who, "roleRef": ref("Role", "identity")}),
		object(rbac, "ClusterRole", meta("computemesh-nodes", ""), m{"rules": []m{rule("", "nodes", "get", "list")}}),
		object(rbac, "ClusterRoleBinding", meta("computemesh-nodes", ""), m{"subjects": who, "roleRef": ref("ClusterRole", "computemesh-nodes")}),
		object("apps/v1", "Deployment", meta("agent", agentNS), m{"spec": m{"replicas": 1,
			"strategy": m{"type": "Recreate"}, "selector": m{"matchLabels": labels},
			"template": m{"metadata": m{"labels": labels}, "spec": pod}}}),
	}}
}

// importCluster serves the manifest that "kubectl apply" installs. The token in
// the address is what authorizes the new cluster, once.
func (s *Server) importCluster(w http.ResponseWriter, r *http.Request) {
	file := importFile.FindStringSubmatch(r.PathValue("file"))
	server := os.Getenv("MESH_AGENT_URL") // the address pods use, if it differs
	if server == "" && hostName.MatchString(r.Host) {
		scheme := "http"
		if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
			scheme = "https"
		}
		server = (&url.URL{Scheme: scheme, Host: r.Host}).String()
	}
	if file == nil || server == "" {
		http.NotFound(w, r)
		return
	}
	var limits []string
	q := r.URL.Query()
	for _, name := range []string{"cpu", "mem", "disk"} {
		if v := q.Get(name); digits.MatchString(v) {
			limits = append(limits, "-"+name, v)
		}
	}
	if v := q.Get("schedule"); scheduleArg.MatchString(v) {
		limits = append(limits, "-schedule", v)
	}
	if q.Get("all") == "1" {
		limits = append(limits, "-all")
	}
	if q.Get("green") == "1" {
		limits = append(limits, "-green")
	}
	reply(w, importList(server, file[1], strings.Join(limits, " ")))
}
