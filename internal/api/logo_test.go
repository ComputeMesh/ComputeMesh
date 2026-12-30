package api

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestCleanLogo(t *testing.T) {
	picture := func(w, h int) *image.NRGBA {
		m := image.NewNRGBA(image.Rect(0, 0, w, h))
		for i := range m.Pix {
			m.Pix[i] = 0xff
		}
		m.Set(0, 0, color.NRGBA{A: 0xff})
		return m
	}
	var wide, photo, huge bytes.Buffer
	_ = png.Encode(&wide, picture(1000, 500))
	_ = jpeg.Encode(&photo, picture(64, 64), nil)
	_ = png.Encode(&huge, picture(5000, 40))
	for _, file := range [][]byte{append(wide.Bytes(), "<script>alert(1)</script>"...), photo.Bytes()} {
		out, err := cleanLogo(file)
		if err != nil {
			t.Fatal(err)
		}
		m, kind, err := image.Decode(bytes.NewReader(out))
		if err != nil || kind != "png" || m.Bounds().Dx() > logoKept || bytes.Contains(out, []byte("script")) {
			t.Fatal(kind, err, m.Bounds())
		}
		if r, _, _, a := m.At(m.Bounds().Dx()-1, m.Bounds().Dy()-1).RGBA(); r < 0xf000 || a != 0xffff {
			t.Fatal("colours changed", r, a)
		}
	}
	if out, _ := cleanLogo(wide.Bytes()); out != nil {
		if m, _ := png.DecodeConfig(bytes.NewReader(out)); m.Width != 256 || m.Height != 128 {
			t.Fatal("proportions changed", m)
		}
	}
	for name, file := range map[string][]byte{"svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script/></svg>`), "huge": huge.Bytes(), "cut": wide.Bytes()[:60], "nothing": nil} {
		if _, err := cleanLogo(file); err == nil {
			t.Error(name, "was accepted")
		}
	}
}
