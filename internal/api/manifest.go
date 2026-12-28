package api

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"computemesh/internal/store"

	"gopkg.in/yaml.v3"
)

// manifest is the part of a Kubernetes Job that ComputeMesh can honour.
// Unknown fields are rejected so nobody believes an ignored setting applies.
type manifest struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Metadata   struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec struct {
		ActiveDeadlineSeconds int `yaml:"activeDeadlineSeconds"`
		Template              struct {
			Spec struct {
				RestartPolicy string      `yaml:"restartPolicy"`
				Containers    []container `yaml:"containers"`
			} `yaml:"spec"`
		} `yaml:"template"`
	} `yaml:"spec"`
}

type container struct {
	Name    string   `yaml:"name"`
	Image   string   `yaml:"image"`
	Command []string `yaml:"command"`
	Args    []string `yaml:"args"`
	Env     []struct {
		Name  string `yaml:"name"`
		Value string `yaml:"value"`
	} `yaml:"env"`
	Resources struct {
		Limits map[string]string `yaml:"limits"`
	} `yaml:"resources"`
}

// quantity reads "512Mi", "2Gi" or a plain byte count and returns MiB, rounded up.
func mib(s string) (int, error) {
	unit := 1.0 / (1 << 20)
	for suffix, u := range map[string]float64{"Mi": 1, "Gi": 1024} {
		if v, ok := strings.CutSuffix(s, suffix); ok {
			s, unit = v, u
		}
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n <= 0 || n*unit > 1<<30 {
		return 0, fmt.Errorf("bad size %q: use Mi or Gi", s)
	}
	return int(math.Ceil(n * unit)), nil
}

func parseManifest(text string) (store.Job, error) {
	j := store.Job{CPU: 1, MemMB: 512, DiskMB: 1024, TimeoutS: 3600, Arch: "amd64"}
	var m manifest
	d := yaml.NewDecoder(strings.NewReader(text))
	d.KnownFields(true)
	if err := d.Decode(&m); err != nil {
		return j, err
	}
	if m.APIVersion != "batch/v1" || m.Kind != "Job" {
		return j, errors.New("need apiVersion: batch/v1 and kind: Job")
	}
	if len(m.Spec.Template.Spec.Containers) != 1 {
		return j, errors.New("need exactly one container")
	}
	j.Name = m.Metadata.Name
	c := m.Spec.Template.Spec.Containers[0]
	j.Image, j.Command = c.Image, append(c.Command, c.Args...)
	for _, e := range c.Env {
		j.Env = append(j.Env, e.Name+"="+e.Value)
	}
	if m.Spec.ActiveDeadlineSeconds != 0 {
		j.TimeoutS = m.Spec.ActiveDeadlineSeconds
	}
	var err error
	for name, v := range c.Resources.Limits {
		switch name {
		case "cpu":
			j.CPU, err = strconv.Atoi(v)
		case "memory":
			j.MemMB, err = mib(v)
		case "ephemeral-storage":
			j.DiskMB, err = mib(v)
		case "nvidia.com/gpu":
			j.GPUs, err = strconv.Atoi(v)
		default:
			err = fmt.Errorf("unsupported limit %q", name)
		}
		if err != nil {
			return j, fmt.Errorf("limit %s (whole CPUs only): %w", name, err)
		}
	}
	return j, nil
}
