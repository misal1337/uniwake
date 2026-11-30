// mkicon draws the app icon (a white power symbol on a blue tile, the same art as web/icon.svg) and
// writes it in every format the three systems want: app.ico for Windows, AppIcon.icns for macOS
// (with the Big Sur margin around the tile) and PNGs for the Linux hicolor theme.
//
//	go run ./cmd/mkicon <out dir>
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

// draw renders the icon at size px. inset is the share of the canvas left clear on each side
// (macOS icons sit inside a margin; Windows and Linux icons fill the square).
func draw(size int, inset float64) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const ss = 5 // samples per axis
	// Art space: the 64×64 SVG, with the tile from 2 to 62.
	tileMin, tileMax := 2.0, 62.0
	span := 64.0 / (1 - 2*inset)
	off := -inset * span
	cx, cy, r := 32.0, 33.17, 16.0
	gap := math.Asin(9.9 / 16)
	const stroke = 5.5
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var tr, tg, tb, ta float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := off + (float64(px)+(float64(sx)+0.5)/ss)/float64(size)*span
					y := off + (float64(py)+(float64(sy)+0.5)/ss)/float64(size)*span
					// The tile: a rounded square, radius 14 (a squircle-ish 0.23 of its side).
					if !inRoundRect(x, y, tileMin, tileMax, 14) {
						continue
					}
					t := (y - tileMin) / (tileMax - tileMin)
					cr, cg, cb := lerp(0x2f, 0x00, t), lerp(0x8c, 0x62, t), lerp(0xff, 0xd6, t)
					// The power symbol.
					dLine := segDist(x, y, 32, 13, 32, 32)
					dx, dy := x-cx, y-cy
					ang := math.Atan2(dx, -dy) // 0 = straight up
					var dArc float64
					if math.Abs(ang) >= gap {
						dArc = math.Abs(math.Hypot(dx, dy) - r)
					} else {
						ex, ey := cx+r*math.Sin(gap), cy-r*math.Cos(gap)
						dArc = math.Min(math.Hypot(x-ex, y-ey), math.Hypot(x-(2*cx-ex), y-ey))
					}
					if math.Min(dLine, dArc) <= stroke/2 {
						cr, cg, cb = 255, 255, 255
					}
					tr += cr
					tg += cg
					tb += cb
					ta++
				}
			}
			if ta == 0 {
				continue
			}
			n := float64(ss * ss)
			img.SetNRGBA(px, py, color.NRGBA{uint8(tr / ta), uint8(tg / ta), uint8(tb / ta), uint8(math.Round(ta / n * 255))})
		}
	}
	return img
}

// drawAdaptive renders one layer of an Android adaptive icon (108 dp canvas, of which the launcher
// shows roughly the middle 72 dp): "bg" is the blue gradient filling the whole canvas, "fg" the white
// power symbol alone, sized as on the tile.
func drawAdaptive(size int, layer string) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const ss = 5
	span := 60.0 * 108 / 72 // the 60-unit tile spans the visible 72 dp
	off := 32 - span/2
	cx, cy, r := 32.0, 33.17, 16.0
	gap := math.Asin(9.9 / 16)
	const stroke = 5.5
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var tr, tg, tb, ta float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := off + (float64(px)+(float64(sx)+0.5)/ss)/float64(size)*span
					y := off + (float64(py)+(float64(sy)+0.5)/ss)/float64(size)*span
					if layer == "bg" {
						t := math.Max(0, math.Min(1, (y-2)/60))
						tr += lerp(0x2f, 0x00, t)
						tg += lerp(0x8c, 0x62, t)
						tb += lerp(0xff, 0xd6, t)
						ta++
						continue
					}
					dLine := segDist(x, y, 32, 13, 32, 32)
					dx, dy := x-cx, y-cy
					ang := math.Atan2(dx, -dy)
					var dArc float64
					if math.Abs(ang) >= gap {
						dArc = math.Abs(math.Hypot(dx, dy) - r)
					} else {
						ex, ey := cx+r*math.Sin(gap), cy-r*math.Cos(gap)
						dArc = math.Min(math.Hypot(x-ex, y-ey), math.Hypot(x-(2*cx-ex), y-ey))
					}
					if math.Min(dLine, dArc) <= stroke/2 {
						tr, tg, tb, ta = tr+255, tg+255, tb+255, ta+1
					}
				}
			}
			if ta == 0 {
				continue
			}
			n := float64(ss * ss)
			img.SetNRGBA(px, py, color.NRGBA{uint8(tr / ta), uint8(tg / ta), uint8(tb / ta), uint8(math.Round(ta / n * 255))})
		}
	}
	return img
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

func inRoundRect(x, y, lo, hi, rad float64) bool {
	if x < lo || x > hi || y < lo || y > hi {
		return false
	}
	qx := math.Max(math.Max(lo+rad-x, x-(hi-rad)), 0)
	qy := math.Max(math.Max(lo+rad-y, y-(hi-rad)), 0)
	return qx*qx+qy*qy <= rad*rad
}

func segDist(x, y, ax, ay, bx, by float64) float64 {
	vx, vy := bx-ax, by-ay
	t := math.Max(0, math.Min(1, ((x-ax)*vx+(y-ay)*vy)/(vx*vx+vy*vy)))
	return math.Hypot(x-(ax+t*vx), y-(ay+t*vy))
}

func pngBytes(img image.Image) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		panic(err)
	}
	return b.Bytes()
}

func writeICO(path string, sizes []int) error {
	var imgs [][]byte
	for _, s := range sizes {
		imgs = append(imgs, pngBytes(draw(s, 0)))
	}
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, [3]uint16{0, 1, uint16(len(sizes))})
	offset := 6 + 16*len(sizes)
	for i, s := range sizes {
		w := uint8(s)
		if s >= 256 {
			w = 0
		}
		b.Write([]byte{w, w, 0, 0})
		binary.Write(&b, binary.LittleEndian, [2]uint16{1, 32})
		binary.Write(&b, binary.LittleEndian, [2]uint32{uint32(len(imgs[i])), uint32(offset)})
		offset += len(imgs[i])
	}
	for _, p := range imgs {
		b.Write(p)
	}
	return os.WriteFile(path, b.Bytes(), 0o644)
}

// writeICNS writes PNG-coded icon entries, which macOS has read since 10.7.
func writeICNS(path string) error {
	const inset = 100.0 / 1024 // Big Sur's grid: an 824 px body on a 1024 px canvas
	entries := []struct {
		typ  string
		size int
	}{{"icp4", 16}, {"icp5", 32}, {"icp6", 64}, {"ic07", 128}, {"ic08", 256}, {"ic09", 512}, {"ic10", 1024}, {"ic11", 32}, {"ic12", 64}, {"ic13", 256}, {"ic14", 512}}
	var body bytes.Buffer
	cache := map[int][]byte{}
	for _, e := range entries {
		p, ok := cache[e.size]
		if !ok {
			p = pngBytes(draw(e.size, inset))
			cache[e.size] = p
		}
		body.WriteString(e.typ)
		binary.Write(&body, binary.BigEndian, uint32(8+len(p)))
		body.Write(p)
	}
	var out bytes.Buffer
	out.WriteString("icns")
	binary.Write(&out, binary.BigEndian, uint32(8+body.Len()))
	out.Write(body.Bytes())
	return os.WriteFile(path, out.Bytes(), 0o644)
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: mkicon <out dir>")
		os.Exit(2)
	}
	dir := os.Args[1]
	must(os.MkdirAll(filepath.Join(dir, "hicolor"), 0o755))
	must(writeICO(filepath.Join(dir, "app.ico"), []int{16, 20, 24, 32, 40, 48, 64, 96, 128, 256}))
	must(writeICNS(filepath.Join(dir, "AppIcon.icns")))
	for _, s := range []int{16, 24, 32, 48, 64, 128, 256, 512} {
		must(os.WriteFile(filepath.Join(dir, "hicolor", fmt.Sprintf("%d.png", s)), pngBytes(draw(s, 0)), 0o644))
	}
	// Android: adaptive icon layers at xxxhdpi (108 dp × 4); the symbol doubles as the monochrome
	// layer for themed icons.
	ad := filepath.Join(dir, "android-res", "mipmap-xxxhdpi")
	must(os.MkdirAll(ad, 0o755))
	must(os.WriteFile(filepath.Join(ad, "ic_bg.png"), pngBytes(drawAdaptive(432, "bg")), 0o644))
	must(os.WriteFile(filepath.Join(ad, "ic_fg.png"), pngBytes(drawAdaptive(432, "fg")), 0o644))
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
