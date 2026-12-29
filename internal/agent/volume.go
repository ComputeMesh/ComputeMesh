package agent

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// A volume travels as a gzipped tar. Only folders and ordinary files are kept:
// a link written by a job must never lead anywhere on the provider's machine.

var errVolumeSize = errors.New("the volume is larger than the job's disk limit")

// unpackVolume fills dir from the archive, writing at most limit bytes and
// nothing outside dir. The files are open to the job's unprivileged user.
func unpackVolume(archive, dir string, limit int64) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("the volume cannot be read: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	r := tar.NewReader(z)
	for files := 0; ; files++ {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("the volume cannot be read: %w", err)
		}
		if files > 100_000 {
			return errors.New("the volume has too many files")
		}
		name := filepath.Clean(h.Name)
		if !filepath.IsLocal(name) || name == "." {
			return fmt.Errorf("the volume holds a bad path %q", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o777); err != nil {
				return err
			}
			if err := root.Chmod(name, 0o777); err != nil {
				return err
			}
		case tar.TypeReg:
			if limit -= h.Size; limit < 0 {
				return errVolumeSize
			}
			if err := root.MkdirAll(filepath.Dir(name), 0o777); err != nil {
				return err
			}
			mode := os.FileMode(0o666)
			if h.Mode&0o111 != 0 {
				mode = 0o777
			}
			out, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, r)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
			if err := root.Chmod(name, mode); err != nil {
				return err
			}
		}
	}
}

// packVolume writes dir as an archive of at most limit bytes of files.
func packVolume(dir, archive string, limit int64) error {
	f, err := os.OpenFile(archive, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	z := gzip.NewWriter(f)
	w := tar.NewWriter(z)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == "." || !(d.IsDir() || d.Type().IsRegular()) {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		h := &tar.Header{Name: path, Mode: int64(info.Mode().Perm()), ModTime: info.ModTime(), Typeflag: tar.TypeDir}
		if d.IsDir() {
			return w.WriteHeader(h)
		}
		if limit -= info.Size(); limit < 0 {
			return errVolumeSize
		}
		h.Typeflag, h.Size = tar.TypeReg, info.Size()
		if err := w.WriteHeader(h); err != nil {
			return err
		}
		in, err := root.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(w, in)
		return err
	})
	if err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	return f.Close()
}
