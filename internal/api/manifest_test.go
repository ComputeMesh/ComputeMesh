package api

import "testing"

const good = `apiVersion: batch/v1
kind: Job
metadata: {name: demo}
spec:
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: main
          image: alpine
          command: ["sh", "-c"]
          args: ["echo hi"]
          env: [{name: A, value: "1"}]
          resources: {limits: {cpu: "2", memory: 2Gi}}
`

func TestManifest(t *testing.T) {
	j, err := parseManifest(good)
	if err != nil || j.CPU != 2 || j.MemMB != 2048 || len(j.Command) != 3 || j.Env[0] != "A=1" {
		t.Fatalf("%+v %v", j, err)
	}
	// A setting we would silently ignore must be refused.
	if _, err := parseManifest(good + "          securityContext: {privileged: true}\n"); err == nil {
		t.Fatal("accepted unsupported field")
	}
}
