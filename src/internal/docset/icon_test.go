package docset

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func solidPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{R: 200, G: 50, B: 20, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestShrinkPNGLarge(t *testing.T) {
	out, err := shrinkPNG(solidPNG(t, 200, 400), 64)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if got := img.Bounds().Size(); got != (image.Point{X: 32, Y: 64}) {
		t.Fatalf("size = %v, want 32x64", got)
	}
	r, g, b, a := img.At(10, 10).RGBA()
	if r>>8 != 200 || g>>8 != 50 || b>>8 != 20 || a>>8 != 255 {
		t.Fatalf("color changed by the filter: %d %d %d %d", r>>8, g>>8, b>>8, a>>8)
	}
}

func TestShrinkPNGSmallUntouched(t *testing.T) {
	raw := solidPNG(t, 32, 32)
	out, err := shrinkPNG(raw, 64)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, raw) {
		t.Fatal("small icon must be returned byte-for-byte")
	}
}

func TestShrinkPNGInvalid(t *testing.T) {
	if _, err := shrinkPNG([]byte("not a png"), 64); err == nil {
		t.Fatal("expected an error for invalid data")
	}
}
