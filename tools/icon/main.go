// Command icon turns the approved source artwork into the Windows icon set.
//
// Run from the repository root:
//
//	go run ./tools/icon
//
// It reads assets/docvault-source.png, crops the rounded navy tile, makes the
// outside corners transparent, and writes:
//
//	assets/docvault.ico        (16–256 px, PNG-compressed)
//	assets/docvault-256.png
//	assets/docvault-32.png     (web favicon)
//
// The .syso resources are generated from the .ico with akavel/rsrc; see
// tools/icon/README.md.
package main

import (
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sort"
)

const (
	sourcePath = "assets/docvault-source.png"
	// The tile's outer radius is about 19% of its edge in the source artwork.
	maskRadius = 0.19
)

func main() {
	f, err := os.Open(sourcePath)
	if err != nil {
		panic(err)
	}
	src, err := png.Decode(f)
	if err != nil {
		panic(err)
	}
	if err := f.Close(); err != nil {
		panic(err)
	}

	minX, minY, maxX, maxY := contentBounds(src)
	w, h := maxX-minX+1, maxY-minY+1
	if w <= 0 || h <= 0 {
		panic("source artwork is empty")
	}
	size := max(w, h)
	radius := int(float64(size) * maskRadius)

	tile := image.NewNRGBA(image.Rect(0, 0, size, size))
	ox := minX - (size-w)/2
	oy := minY - (size-h)/2
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if !insideRounded(x, y, 0, 0, size, size, radius) {
				continue
			}
			sx, sy := ox+x, oy+y
			if sx < src.Bounds().Min.X || sx >= src.Bounds().Max.X || sy < src.Bounds().Min.Y || sy >= src.Bounds().Max.Y {
				continue
			}
			tile.Set(x, y, src.At(sx, sy))
		}
	}

	sizes := []int{16, 24, 32, 48, 64, 128, 256}
	images := make([]*image.NRGBA, len(sizes))
	for i, size := range sizes {
		images[i] = downscale(tile, size)
	}
	if err := os.MkdirAll("assets", 0o755); err != nil {
		panic(err)
	}
	if err := writePNG(filepath.Join("assets", "docvault-256.png"), images[len(images)-1]); err != nil {
		panic(err)
	}
	if err := writePNG(filepath.Join("assets", "docvault-32.png"), images[2]); err != nil {
		panic(err)
	}
	if err := writeICO(filepath.Join("assets", "docvault.ico"), sizes, images); err != nil {
		panic(err)
	}
}

// contentBounds finds the dark rounded tile against the white source background.
func contentBounds(src image.Image) (minX, minY, maxX, maxY int) {
	b := src.Bounds()
	minX, minY = b.Max.X, b.Max.Y
	maxX, maxY = b.Min.X-1, b.Min.Y-1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := src.At(x, y).RGBA()
			if r < 0xF800 || g < 0xF800 || bl < 0xF800 {
				if x < minX {
					minX = x
				}
				if y < minY {
					minY = y
				}
				if x > maxX {
					maxX = x
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}
	return
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func insideRounded(x, y, x0, y0, x1, y1, r int) bool {
	if x < x0 || x >= x1 || y < y0 || y >= y1 {
		return false
	}
	if r <= 0 {
		return true
	}
	cx, cy := x, y
	switch {
	case x < x0+r && y < y0+r:
		cx, cy = x0+r, y0+r
	case x >= x1-r && y < y0+r:
		cx, cy = x1-r, y0+r
	case x < x0+r && y >= y1-r:
		cx, cy = x0+r, y1-r
	case x >= x1-r && y >= y1-r:
		cx, cy = x1-r, y1-r
	default:
		return true
	}
	dx, dy := x-cx, y-cy
	return dx*dx+dy*dy <= r*r
}

func downscale(src *image.NRGBA, size int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	edge := src.Bounds().Dx()
	step := float64(edge) / float64(size)
	const samples = 8
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var sr, sg, sb, sa float64
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					fx := int((float64(x) + (float64(sx)+0.5)/samples) * step)
					fy := int((float64(y) + (float64(sy)+0.5)/samples) * step)
					if fx >= edge {
						fx = edge - 1
					}
					if fy >= edge {
						fy = edge - 1
					}
					c := src.NRGBAAt(fx, fy)
					a := float64(c.A)
					sr += float64(c.R) * a
					sg += float64(c.G) * a
					sb += float64(c.B) * a
					sa += a
				}
			}
			if sa == 0 {
				continue
			}
			n := float64(samples * samples)
			dst.SetNRGBA(x, y, color.NRGBA{
				uint8(sr/sa + 0.5),
				uint8(sg/sa + 0.5),
				uint8(sb/sa + 0.5),
				uint8(sa/n + 0.5),
			})
		}
	}
	return dst
}

func writeICO(path string, sizes []int, images []*image.NRGBA) error {
	type entry struct {
		size int
		data []byte
	}
	entries := make([]entry, 0, len(sizes))
	for i, size := range sizes {
		var buf bytesBuffer
		if err := png.Encode(&buf, images[i]); err != nil {
			return err
		}
		entries = append(entries, entry{size: size, data: buf.Bytes()})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].size < entries[j].size })

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	var header [6]byte
	binary.LittleEndian.PutUint16(header[2:], 1)
	binary.LittleEndian.PutUint16(header[4:], uint16(len(entries)))
	if _, err := f.Write(header[:]); err != nil {
		return err
	}

	offset := 6 + 16*len(entries)
	for _, e := range entries {
		var b [16]byte
		if e.size < 256 {
			b[0] = byte(e.size)
			b[1] = byte(e.size)
		}
		binary.LittleEndian.PutUint16(b[4:], 1)  // planes
		binary.LittleEndian.PutUint16(b[6:], 32) // bpp
		binary.LittleEndian.PutUint32(b[8:], uint32(len(e.data)))
		binary.LittleEndian.PutUint32(b[12:], uint32(offset))
		if _, err := f.Write(b[:]); err != nil {
			return err
		}
		offset += len(e.data)
	}
	for _, e := range entries {
		if _, err := f.Write(e.data); err != nil {
			return err
		}
	}
	return nil
}

type bytesBuffer struct{ b []byte }

func (w *bytesBuffer) Write(p []byte) (int, error) {
	w.b = append(w.b, p...)
	return len(p), nil
}
func (w *bytesBuffer) Bytes() []byte { return w.b }
