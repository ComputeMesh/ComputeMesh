package main

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	goruntime "runtime"
	"strconv"
	"time"

	"computemesh/internal/agent"
	"computemesh/internal/pki"
	"computemesh/internal/update"
)

// Set by the build. An agent built without them never updates itself.
var version, updateKey string

// expiresWithin reports whether a certificate has less than d left.
func expiresWithin(certPEM string, d time.Duration) bool {
	b, _ := pem.Decode([]byte(certPEM))
	if b == nil {
		return false
	}
	c, err := x509.ParseCertificate(b.Bytes)
	return err == nil && time.Until(c.NotAfter) < d
}

// renewCertificate replaces the machine's certificate in its last year.
func renewCertificate(cfg *config, path string) error {
	if !expiresWithin(cfg.Cert, 365*24*time.Hour) {
		return nil
	}
	conf, err := pki.Client([]byte(cfg.CA), []byte(cfg.Cert), []byte(cfg.Key))
	if err != nil {
		return err
	}
	csr, key, err := pki.Request()
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]string{"csr": string(csr)})
	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: conf}}
	req, err := http.NewRequest("POST", fmt.Sprintf("%s/v1/nodes/%d/certificate", cfg.Server, cfg.ID), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var out struct{ Cert string }
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&out) != nil || out.Cert == "" {
		return errors.New(res.Status)
	}
	cfg.Cert, cfg.Key = out.Cert, string(key)
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	// Written beside and renamed, so a crash cannot lose the identity.
	if err := os.WriteFile(path+".new", data, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

// idle looks for a new agent build once an hour, between jobs.
func idle(cfg *config, path string, updated func()) func() {
	var last time.Time
	return func() {
		current, _ := strconv.ParseInt(version, 10, 64)
		if updateKey == "" || cfg.Server == "" || cfg.Runtime == "k8s" || time.Since(last) < time.Hour {
			return
		}
		last = time.Now()
		self, err := os.Executable()
		if err != nil {
			log.Print(err)
			return
		}
		ctx, stop := context.WithTimeout(context.Background(), 5*time.Minute)
		defer stop()
		ok, err := update.Apply(ctx, agent.HTTP, cfg.Server, "agent-"+goruntime.GOOS+"-"+goruntime.GOARCH, updateKey, current, self)
		if err != nil {
			log.Print("no update: ", err)
		} else if ok {
			updated()
		}
	}
}
