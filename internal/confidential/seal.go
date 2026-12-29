// Package confidential is what a customer's computer and a confidential virtual
// machine share: how a job is sealed, and what the machine says about itself.
// Neither ComputeMesh nor the owner of the machine can open a sealed job.
package confidential

import (
	"bufio"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
)

// What a stream holds. Each kind has its own key, so a result cannot be passed
// off as a job.
const (
	JobStream    = "job"
	ResultStream = "result"
)

const (
	sealMagic = "MESHSEAL1\n"
	saltSize  = 32
	chunkSize = 64 << 10
)

// ErrSealed means the data is damaged, was changed or cut, or has another key.
var ErrSealed = errors.New("the sealed data cannot be opened: wrong key, damaged or changed")

func streamCipher(secret, salt []byte, kind string) (cipher.AEAD, error) {
	if len(secret) != 32 {
		return nil, errors.New("a job key is 32 bytes")
	}
	key, err := hkdf.Key(sha256.New, secret, salt, "computemesh confidential v1 "+kind, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// chunkNonce numbers a chunk and marks the last one, so chunks cannot be
// reordered, repeated or left out.
func chunkNonce(n uint64, last bool) []byte {
	b := make([]byte, 12)
	binary.BigEndian.PutUint64(b[3:11], n)
	if last {
		b[11] = 1
	}
	return b
}

// Seal encrypts everything in from with AES-256-GCM, in chunks.
func Seal(to io.Writer, from io.Reader, secret []byte, kind string) error {
	salt := make([]byte, saltSize)
	_, _ = rand.Read(salt) // never fails
	aead, err := streamCipher(secret, salt, kind)
	if err != nil {
		return err
	}
	if _, err := to.Write(append([]byte(sealMagic), salt...)); err != nil {
		return err
	}
	r := bufio.NewReaderSize(from, chunkSize)
	plain, sealed := make([]byte, chunkSize), make([]byte, 0, chunkSize+aead.Overhead())
	for n := uint64(0); ; n++ {
		size, err := io.ReadFull(r, plain)
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return err
		}
		_, end := r.Peek(1)
		if end != nil && !errors.Is(end, io.EOF) {
			return end
		}
		if _, err := to.Write(aead.Seal(sealed, chunkNonce(n, end != nil), plain[:size], nil)); err != nil {
			return err
		}
		if end != nil {
			return nil
		}
	}
}

type opener struct {
	from  *bufio.Reader
	aead  cipher.AEAD
	n     uint64
	chunk []byte
	left  []byte
	done  bool
}

// Open decrypts a sealed stream. Only when it returns io.EOF was the stream
// whole: what was read before any other error must not be used.
func Open(from io.Reader, secret []byte, kind string) (io.Reader, error) {
	r := bufio.NewReaderSize(from, chunkSize+16)
	head := make([]byte, len(sealMagic)+saltSize)
	if _, err := io.ReadFull(r, head); err != nil || !bytes.HasPrefix(head, []byte(sealMagic)) {
		return nil, ErrSealed
	}
	aead, err := streamCipher(secret, head[len(sealMagic):], kind)
	if err != nil {
		return nil, err
	}
	return &opener{from: r, aead: aead, chunk: make([]byte, chunkSize+aead.Overhead())}, nil
}

func (o *opener) Read(p []byte) (int, error) {
	for len(o.left) == 0 {
		if o.done {
			return 0, io.EOF
		}
		size, err := io.ReadFull(o.from, o.chunk)
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
			if errors.Is(err, io.EOF) {
				err = ErrSealed // the last chunk is missing
			}
			return 0, err
		}
		_, end := o.from.Peek(1)
		if end != nil && !errors.Is(end, io.EOF) {
			return 0, end
		}
		if o.left, err = o.aead.Open(o.chunk[:0], chunkNonce(o.n, end != nil), o.chunk[:size], nil); err != nil {
			return 0, ErrSealed
		}
		o.done, o.n = end != nil, o.n+1
	}
	n := copy(p, o.left)
	o.left = o.left[n:]
	return n, nil
}
