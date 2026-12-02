package imaging

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestDownscale(t *testing.T) {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 300, 100)))
	_, w, h, err := Downscale(b.Bytes(), 150)
	if err != nil || w != 150 || h != 50 {
		t.Fatal(w, h, err)
	}
	_, w, _, _ = Downscale(b.Bytes(), 1000)
	if w != 300 {
		t.Fatal("upscaled")
	}
	if _, _, _, err := Downscale([]byte("nope"), 10); err == nil {
		t.Fatal("garbage decoded")
	}
}
