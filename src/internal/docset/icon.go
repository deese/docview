package docset

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
)

// maxIconSide is the largest icon edge served to the interface. The sidebar
// draws icons at 22 px, so 64 px still covers 3x display scaling.
const maxIconSide = 64

// IconPNG returns the docset icon as PNG bytes, shrunk to maxIconSide when the
// bundled file is larger. The result is computed once and kept in memory.
func (d *Docset) IconPNG() ([]byte, error) {
	d.iconMu.Lock()
	defer d.iconMu.Unlock()
	if d.iconData != nil {
		return d.iconData, nil
	}
	raw, err := os.ReadFile(d.Icon)
	if err != nil {
		return nil, err
	}
	data, err := shrinkPNG(raw, maxIconSide)
	if err != nil {
		return nil, err
	}
	d.iconData = data
	return data, nil
}

// shrinkPNG downscales a PNG so neither edge exceeds maxSide, keeping the
// aspect ratio. Images already small enough are returned untouched.
func shrinkPNG(raw []byte, maxSide int) ([]byte, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= maxSide && cfg.Height <= maxSide {
		return raw, nil
	}
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}

	scale := float64(maxSide) / float64(max(cfg.Width, cfg.Height))
	newW := max(1, int(float64(cfg.Width)*scale+0.5))
	newH := max(1, int(float64(cfg.Height)*scale+0.5))
	dst := image.NewRGBA(image.Rect(0, 0, newW, newH))
	b := src.Bounds()

	// Box filter: each target pixel averages the source block it covers.
	// RGBA() is alpha-premultiplied, which is what image.RGBA stores.
	for dy := range newH {
		y0 := b.Min.Y + dy*cfg.Height/newH
		y1 := max(y0+1, b.Min.Y+(dy+1)*cfg.Height/newH)
		for dx := range newW {
			x0 := b.Min.X + dx*cfg.Width/newW
			x1 := max(x0+1, b.Min.X+(dx+1)*cfg.Width/newW)
			var r, g, bl, a, n uint64
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					pr, pg, pb, pa := src.At(x, y).RGBA()
					r, g, bl, a, n = r+uint64(pr), g+uint64(pg), bl+uint64(pb), a+uint64(pa), n+1
				}
			}
			dst.SetRGBA(dx, dy, color.RGBA{
				R: uint8(r / n >> 8), G: uint8(g / n >> 8), B: uint8(bl / n >> 8), A: uint8(a / n >> 8),
			})
		}
	}

	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
