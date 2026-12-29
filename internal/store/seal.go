package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
)

// Job variables, storage links and logs can hold secrets, so they are stored
// encrypted (AES-256-GCM) when the store has a key. A stored value says so with
// a prefix that no variable name or address can start with.
const sealed = "enc:v1:"

// Erased stands for variables that were removed when their job finished.
const Erased = "erased"

func (s *Store) aead() (cipher.AEAD, error) {
	block, err := aes.NewCipher(s.Secret)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Seal encrypts a value. An empty value, or a store without a key, keeps it.
func (s *Store) Seal(v string) (string, error) {
	if v == "" || s.Secret == nil {
		return v, nil
	}
	a, err := s.aead()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return sealed + base64.StdEncoding.EncodeToString(a.Seal(nonce, nonce, []byte(v), nil)), nil
}

// Open reverses Seal. A value that was never sealed is returned as it is.
func (s *Store) Open(v string) (string, error) {
	data, ok := strings.CutPrefix(v, sealed)
	if !ok {
		return v, nil
	}
	damaged := errors.New("a stored value cannot be decrypted: is this the server's own key?")
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil || s.Secret == nil {
		return "", damaged
	}
	a, err := s.aead()
	if err != nil || len(raw) < a.NonceSize() {
		return "", damaged
	}
	plain, err := a.Open(nil, raw[:a.NonceSize()], raw[a.NonceSize():], nil)
	if err != nil {
		return "", damaged
	}
	return string(plain), nil
}

// sealJob returns a copy of the job as it is to be stored.
func (s *Store) sealJob(j Job) (Job, error) {
	env := make([]string, len(j.Env))
	var err error
	for i, v := range j.Env {
		if env[i], err = s.Seal(v); err != nil {
			return j, err
		}
	}
	j.Env = env
	if j.InputURL, err = s.Seal(j.InputURL); err != nil {
		return j, err
	}
	j.OutputURL, err = s.Seal(j.OutputURL)
	return j, err
}

// OpenJob decrypts a job as read from the database.
func (s *Store) OpenJob(j *Job) (err error) {
	for i := range j.Env {
		if j.Env[i], err = s.Open(j.Env[i]); err != nil {
			return err
		}
	}
	for _, f := range []*string{&j.InputURL, &j.OutputURL, &j.Logs} {
		if *f, err = s.Open(*f); err != nil {
			return err
		}
	}
	return nil
}

// SealStored encrypts what was stored before encryption, when the server starts.
func (s *Store) SealStored(ctx context.Context) error {
	if s.Secret == nil {
		return nil
	}
	const clear = `v <> '' AND v <> 'erased' AND v NOT LIKE 'enc:v1:%'`
	rows, err := s.DB.Query(ctx, `SELECT id, env, input_url, output_url, logs FROM jobs
		WHERE EXISTS (SELECT 1 FROM unnest(env || ARRAY[input_url, output_url, logs]) v WHERE `+clear+`)`)
	if err != nil {
		return err
	}
	var old []Job
	for rows.Next() {
		var j Job
		if err := rows.Scan(&j.ID, &j.Env, &j.InputURL, &j.OutputURL, &j.Logs); err != nil {
			return err
		}
		old = append(old, j)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, j := range old {
		// Values already sealed, or erased, are opened first so none is sealed twice.
		if err := s.OpenJob(&j); err != nil {
			return err
		}
		c, err := s.sealJob(j)
		if err != nil {
			return err
		}
		for _, f := range []struct{ was, now *string }{{&j.InputURL, &c.InputURL}, {&j.OutputURL, &c.OutputURL}} {
			if *f.was == Erased {
				*f.now = Erased
			}
		}
		if len(j.Env) == 1 && j.Env[0] == Erased {
			c.Env = j.Env
		}
		if c.Logs, err = s.Seal(j.Logs); err != nil {
			return err
		}
		if _, err := s.DB.Exec(ctx, `UPDATE jobs SET env=$2, input_url=$3, output_url=$4, logs=$5 WHERE id=$1`,
			j.ID, c.Env, c.InputURL, c.OutputURL, c.Logs); err != nil {
			return err
		}
	}
	return nil
}
