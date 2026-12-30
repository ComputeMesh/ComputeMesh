package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	_ "image/jpeg" // the formats a logo can have
	"image/png"
	"net/http"
	"regexp"

	"computemesh/internal/store"
)

const (
	logoBytes = 1 << 20 // of the file as it is sent
	logoSide  = 4096    // widest file accepted
	logoKept  = 256     // widest logo kept
)

var logoName = regexp.MustCompile(`^[0-9a-f]{64}$`)

// cleanLogo reads a PNG or JPEG and draws it again, no wider than logoKept.
// What a browser gets is therefore always our own PNG: nothing else that was in
// the file, such as a location or a script, survives.
func cleanLogo(file []byte) ([]byte, error) {
	size, _, err := image.DecodeConfig(bytes.NewReader(file))
	if err != nil {
		return nil, errors.New("the logo must be a PNG or JPEG file")
	}
	// Checked before decoding: a small file can unpack to a huge picture.
	if size.Width < 32 || size.Height < 32 || size.Width > logoSide || size.Height > logoSide {
		return nil, errors.New("the logo must be between 32 and 4096 pixels wide and high")
	}
	from, _, err := image.Decode(bytes.NewReader(file))
	if err != nil {
		return nil, errors.New("this image file is damaged")
	}
	b := from.Bounds()
	w, h := b.Dx(), b.Dy()
	if most := max(w, h); most > logoKept {
		w, h = max(1, w*logoKept/most), max(1, h*logoKept/most)
	}
	to := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			to.Set(x, y, average(from, image.Rect(b.Min.X+x*b.Dx()/w, b.Min.Y+y*b.Dy()/h, b.Min.X+(x+1)*b.Dx()/w, b.Min.Y+(y+1)*b.Dy()/h)))
		}
	}
	var out bytes.Buffer
	err = png.Encode(&out, to)
	return out.Bytes(), err
}

// average is the mean colour of a part of an image.
func average(from image.Image, part image.Rectangle) color.Color {
	var r, g, b, a, n uint64
	for y := part.Min.Y; y < part.Max.Y; y++ {
		for x := part.Min.X; x < part.Max.X; x++ {
			pr, pg, pb, pa := from.At(x, y).RGBA()
			r, g, b, a, n = r+uint64(pr), g+uint64(pg), b+uint64(pb), a+uint64(pa), n+1
		}
	}
	return color.RGBA64{R: uint16(r / n), G: uint16(g / n), B: uint16(b / n), A: uint16(a / n)} // #nosec G115 -- a mean of 16 bit values
}

// setLogo takes a company's new logo, or removes it. Others see a new one only
// after the operator approves it: a logo can claim to be somebody else.
func (s *Server) setLogo(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Image []byte `json:"image"` // empty removes it
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, logoBytes*4/3+1024)).Decode(&req); err != nil || len(req.Image) > logoBytes {
		http.Error(w, "the logo must be smaller than 1 MB", http.StatusBadRequest)
		return
	}
	var clean []byte
	if len(req.Image) > 0 {
		var err error
		if clean, err = cleanLogo(req.Image); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	if err := s.Sched.SetLogo(r.Context(), *u.ID, clean); err != nil {
		fail(w, err)
	}
}

// logo serves a picture by the hash of its content, to people who are signed in.
func (s *Server) logo(w http.ResponseWriter, r *http.Request, u store.User) {
	name := r.PathValue("hash")
	if !logoName.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	data, err := s.Sched.Logo(r.Context(), u, name)
	if err != nil {
		fail(w, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(data)
}

// approveLogo is the operator's answer to a new logo.
func (s *Server) approveLogo(w http.ResponseWriter, r *http.Request, u store.User) {
	if !u.Admin() {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var req struct {
		ID       int64  `json:"id"`
		Logo     string `json:"logo"` // the one that was looked at
		Approved bool   `json:"approved"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Sched.ApproveLogo(r.Context(), req.ID, req.Logo, req.Approved); err != nil {
		fail(w, err)
	}
}
