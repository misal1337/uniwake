//go:build windows && amd64

package main

// Drawing for the Windows window. Everything is painted with Direct2D into one 32-bit premultiplied
// bitmap that the window shows as is: where it's transparent, the Mica or Acrylic backdrop shows.
// Text is DirectWrite's, in greyscale with Windows' own rendering settings (the system's gamma and
// contrast), the same on every backdrop. That is how Windows 11's own Mica apps draw text; colour
// ClearType can't be used on a see-through background by anyone.

import (
	"image"
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	gdi32               = windows.NewLazySystemDLL("gdi32.dll")
	pCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	pSelectObject       = gdi32.NewProc("SelectObject")
	pDeleteObject       = gdi32.NewProc("DeleteObject")
	pDeleteDC           = gdi32.NewProc("DeleteDC")
	pBitBlt             = gdi32.NewProc("BitBlt")
	pGdiFlush           = gdi32.NewProc("GdiFlush")
)

// rgba is a colour with straight alpha, 0..1.
type rgba struct{ r, g, b, a float32 }

func hexColor(s string, a float32) rgba {
	var v uint32
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9':
			v = v<<4 | uint32(c-'0')
		case c >= 'a' && c <= 'f':
			v = v<<4 | uint32(c-'a'+10)
		case c >= 'A' && c <= 'F':
			v = v<<4 | uint32(c-'A'+10)
		}
	}
	return rgba{float32(v>>16&255) / 255, float32(v>>8&255) / 255, float32(v&255) / 255, a}
}
func gray(v int, a float32) rgba {
	return rgba{float32(v) / 255, float32(v) / 255, float32(v) / 255, a}
}
func (c rgba) alpha(a float32) rgba {
	c.a *= a
	return c
}

// fontSpec picks a text format: size in dips, weight (400, 600 …), family 0 text, 1 icons, 2 mono.
type fontSpec struct {
	size   float32
	weight int
	family int
}

var (
	fBody   = fontSpec{14, 400, 0}
	fBodyB  = fontSpec{14, 600, 0}
	fSmall  = fontSpec{12, 400, 0}
	fSmallB = fontSpec{12, 600, 0}
	fTitle  = fontSpec{20, 600, 0}
	fMono   = fontSpec{13, 400, 2}
	fIcon   = fontSpec{16, 400, 1}
	fIconS  = fontSpec{10, 400, 1}
)

type textOpts struct {
	align    int // 0 leading, 1 centre, 2 trailing
	vcenter  bool
	wrap     bool
	ellipsis bool
}

// textRun is a piece of rich text: its own colour (zero alpha: the default) and weight.
type textRun struct {
	s      string
	color  rgba
	weight int
}

type gfx struct {
	d2d, dw, rt, brush, params uintptr
	memDC, bmp                 uintptr
	bits                       unsafe.Pointer
	w, h                       int
	scale                      float32 // device pixels per dip
	families                   [3]string
	fonts                      map[fontSpec]uintptr
	signs                      map[uintptr]uintptr // ellipsis sign per text format
	effects                    []uintptr           // brushes made for rich text this frame
	bitmaps                    map[string]uintptr
	dry                        bool // measuring only: nothing is drawn
	drawing                    bool
}

func (g *gfx) init() bool {
	if r, _, _ := pD2D1CreateFactory.Call(0, uintptr(unsafe.Pointer(&iidD2DFactory)), 0, uintptr(unsafe.Pointer(&g.d2d))); r != 0 {
		return false
	}
	if r, _, _ := pDWriteCreateFactory.Call(0, uintptr(unsafe.Pointer(&iidDWFactory)), uintptr(unsafe.Pointer(&g.dw))); r != 0 {
		return false
	}
	comCall(g.dw, dwCreateRenderingParams, uintptr(unsafe.Pointer(&g.params)))
	g.families = [3]string{
		g.pickFamily("Segoe UI Variable Text", "Segoe UI"),
		g.pickFamily("Segoe Fluent Icons", "Segoe MDL2 Assets"),
		g.pickFamily("Cascadia Mono", "Consolas"),
	}
	g.fonts = map[fontSpec]uintptr{}
	g.signs = map[uintptr]uintptr{}
	g.bitmaps = map[string]uintptr{}
	g.scale = 1
	return true
}

func (g *gfx) pickFamily(want, fallback string) string {
	var coll uintptr
	if comCall(g.dw, dwGetSystemFontCollection, uintptr(unsafe.Pointer(&coll)), 0) != 0 || coll == 0 {
		return fallback
	}
	defer comRelease(coll)
	name, _ := windows.UTF16PtrFromString(want)
	var idx uint32
	var found int32
	comCall(coll, fcFindFamilyName, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&idx)), uintptr(unsafe.Pointer(&found)))
	if found != 0 {
		return want
	}
	return fallback
}

// setScale changes the DPI: fonts are made for device pixels, so they are made again.
func (g *gfx) setScale(s float32) {
	if s == g.scale {
		return
	}
	g.scale = s
	for _, sign := range g.signs {
		comRelease(sign)
	}
	for _, f := range g.fonts {
		comRelease(f)
	}
	g.fonts = map[fontSpec]uintptr{}
	g.signs = map[uintptr]uintptr{}
	g.dropBitmaps()
}

func (g *gfx) dropBitmaps() {
	for _, b := range g.bitmaps {
		comRelease(b)
	}
	g.bitmaps = map[string]uintptr{}
}

func (g *gfx) resize(w, h int) {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	if w == g.w && h == g.h && g.memDC != 0 {
		return
	}
	if g.memDC != 0 {
		pDeleteObject.Call(g.bmp)
		pDeleteDC.Call(g.memDC)
	}
	g.w, g.h = w, h
	type bmpInfo struct {
		size                 uint32
		width, height        int32
		planes, bitCount     uint16
		compression, sizeImg uint32
		xppm, yppm           int32
		clrUsed, clrImp      uint32
		colors               uint32
	}
	bi := bmpInfo{width: int32(w), height: -int32(h), planes: 1, bitCount: 32}
	bi.size = 40
	g.memDC, _, _ = pCreateCompatibleDC.Call(0)
	var bits uintptr
	g.bmp, _, _ = pCreateDIBSection.Call(g.memDC, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	g.bits = at(bits)
	pSelectObject.Call(g.memDC, g.bmp)
}

// begin starts a frame on the backbuffer, cleared to bg.
func (g *gfx) begin(bg rgba) bool {
	if g.rt == 0 {
		p := d2dRTProps{typ: 1, format: 87, alpha: 1, dpiX: 96, dpiY: 96} // software, BGRA, premultiplied; device pixels
		if comCall(g.d2d, d2fCreateDCRenderTarget, uintptr(unsafe.Pointer(&p)), uintptr(unsafe.Pointer(&g.rt))) != 0 || g.rt == 0 {
			g.rt = 0
			return false
		}
		white := d2dColor{1, 1, 1, 1}
		comCall(g.rt, rtCreateSolidColorBrush, uintptr(unsafe.Pointer(&white)), 0, uintptr(unsafe.Pointer(&g.brush)))
		comCall(g.rt, rtSetTextAntialiasMode, 2) // greyscale
		if g.params != 0 {
			comCall(g.rt, rtSetTextRenderingParam, g.params)
		}
	}
	r := rect32{0, 0, int32(g.w), int32(g.h)}
	if comCall(g.rt, rtBindDC, g.memDC, uintptr(unsafe.Pointer(&r))) != 0 {
		return false
	}
	comCall(g.rt, rtBeginDraw)
	clr := d2dColor{bg.r, bg.g, bg.b, bg.a}
	comCall(g.rt, rtClear, uintptr(unsafe.Pointer(&clr)))
	g.drawing = true
	return true
}

// end finishes the frame and copies it to the window's DC.
func (g *gfx) end(hdc uintptr) {
	g.drawing = false
	hr := comCall(g.rt, rtEndDraw, 0, 0)
	for _, b := range g.effects {
		comRelease(b)
	}
	g.effects = g.effects[:0]
	if hr != 0 { // the target is lost: start over next frame
		g.dropBitmaps()
		comRelease(g.brush)
		comRelease(g.rt)
		g.rt, g.brush = 0, 0
	}
	pGdiFlush.Call()
	pBitBlt.Call(hdc, 0, 0, uintptr(g.w), uintptr(g.h), g.memDC, 0, 0, 0x00CC0020) // SRCCOPY
}

func (g *gfx) color(c rgba) uintptr {
	col := d2dColor{c.r, c.g, c.b, c.a}
	comCall(g.brush, brSetColor, uintptr(unsafe.Pointer(&col)))
	return g.brush
}

func (g *gfx) on() bool { return !g.dry && g.drawing }

func (g *gfx) fillRect(x, y, w, h float32, c rgba) {
	if !g.on() || c.a <= 0 {
		return
	}
	r := d2dRect{x, y, x + w, y + h}
	comCall(g.rt, rtFillRectangle, uintptr(unsafe.Pointer(&r)), g.color(c))
}

func (g *gfx) fillRound(x, y, w, h, rad float32, c rgba) {
	if !g.on() || c.a <= 0 {
		return
	}
	r := d2dRoundRect{d2dRect{x, y, x + w, y + h}, rad, rad}
	comCall(g.rt, rtFillRoundedRectangle, uintptr(unsafe.Pointer(&r)), g.color(c))
}

// strokeRound draws a border of width th inside the rectangle.
func (g *gfx) strokeRound(x, y, w, h, rad, th float32, c rgba) {
	if !g.on() || c.a <= 0 {
		return
	}
	in := th / 2
	r := d2dRoundRect{d2dRect{x + in, y + in, x + w - in, y + h - in}, rad - in, rad - in}
	comCall(g.rt, rtDrawRoundedRectangle, uintptr(unsafe.Pointer(&r)), g.color(c), f32(th), 0)
}

func (g *gfx) fillCircle(cx, cy, rad float32, c rgba) {
	if !g.on() || c.a <= 0 {
		return
	}
	e := d2dEllipse{cx, cy, rad, rad}
	comCall(g.rt, rtFillEllipse, uintptr(unsafe.Pointer(&e)), g.color(c))
}

func (g *gfx) strokeCircle(cx, cy, rad, th float32, c rgba) {
	if !g.on() || c.a <= 0 {
		return
	}
	e := d2dEllipse{cx, cy, rad, rad}
	comCall(g.rt, rtDrawEllipse, uintptr(unsafe.Pointer(&e)), g.color(c), f32(th), 0)
}

func (g *gfx) line(x0, y0, x1, y1, th float32, c rgba) {
	if !g.on() || c.a <= 0 {
		return
	}
	comCall(g.rt, rtDrawLine, pt2(x0, y0), pt2(x1, y1), g.color(c), f32(th), 0)
}

func (g *gfx) pushClip(x, y, w, h float32) {
	if !g.on() {
		return
	}
	r := d2dRect{x, y, x + w, y + h}
	comCall(g.rt, rtPushAxisAlignedClip, uintptr(unsafe.Pointer(&r)), 1) // aliased: crisp edges
}

func (g *gfx) popClip() {
	if g.on() {
		comCall(g.rt, rtPopAxisAlignedClip)
	}
}

// ---- text ----

func (g *gfx) font(f fontSpec) uintptr {
	if h, ok := g.fonts[f]; ok {
		return h
	}
	fam, _ := windows.UTF16PtrFromString(g.families[f.family])
	loc, _ := windows.UTF16PtrFromString("en-us")
	var h uintptr
	comCall(g.dw, dwCreateTextFormat, uintptr(unsafe.Pointer(fam)), 0, uintptr(f.weight), 0, 5,
		f32(f.size*g.scale), uintptr(unsafe.Pointer(loc)), uintptr(unsafe.Pointer(&h)))
	g.fonts[f] = h
	return h
}

// layout makes a DirectWrite text layout; the caller releases it.
func (g *gfx) layout(s string, f fontSpec, w, h float32, o textOpts) uintptr {
	u, _ := windows.UTF16FromString(s)
	n := len(u) - 1
	if n < 0 {
		n = 0
	}
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	format := g.font(f)
	var l uintptr
	if comCall(g.dw, dwCreateTextLayout, uintptr(unsafe.Pointer(&u[0])), uintptr(n), format, f32(w), f32(h), uintptr(unsafe.Pointer(&l))) != 0 {
		return 0
	}
	align := []uintptr{0, 2, 1}[o.align]
	comCall(l, tfSetTextAlignment, align)
	if o.vcenter {
		comCall(l, tfSetParagraphAlignment, 2)
	}
	if o.wrap {
		comCall(l, tfSetWordWrapping, 0)
	} else {
		comCall(l, tfSetWordWrapping, 1)
	}
	if o.ellipsis {
		sign, ok := g.signs[format]
		if !ok {
			comCall(g.dw, dwCreateEllipsisSign, format, uintptr(unsafe.Pointer(&sign)))
			g.signs[format] = sign
		}
		t := dwTrimming{granularity: 1}
		comCall(l, tfSetTrimming, uintptr(unsafe.Pointer(&t)), sign)
	}
	return l
}

func snap(v float32) float32 { return float32(math.Round(float64(v))) }

// text draws s in the box (x, y, w, h).
func (g *gfx) text(s string, f fontSpec, x, y, w, h float32, c rgba, o textOpts) {
	if !g.on() || s == "" || c.a <= 0 {
		return
	}
	l := g.layout(s, f, w, h, o)
	if l == 0 {
		return
	}
	comCall(g.rt, rtDrawTextLayout, pt2(snap(x), snap(y)), l, g.color(c), 2) // clip to the box
	comRelease(l)
}

// runs draws rich text: each run in its own colour and weight.
func (g *gfx) runs(rs []textRun, f fontSpec, x, y, w, h float32, def rgba, o textOpts) {
	if !g.on() {
		return
	}
	s := ""
	for _, r := range rs {
		s += r.s
	}
	if s == "" {
		return
	}
	l := g.layout(s, f, w, h, o)
	if l == 0 {
		return
	}
	pos := 0
	for _, r := range rs {
		u, _ := windows.UTF16FromString(r.s)
		n := len(u) - 1
		if r.color.a > 0 {
			col := d2dColor{r.color.r, r.color.g, r.color.b, r.color.a}
			var br uintptr
			comCall(g.rt, rtCreateSolidColorBrush, uintptr(unsafe.Pointer(&col)), 0, uintptr(unsafe.Pointer(&br)))
			if br != 0 {
				g.effects = append(g.effects, br)
				comCall(l, tlSetDrawingEffect, br, textRange(pos, n))
			}
		}
		if r.weight != 0 && r.weight != f.weight {
			comCall(l, tlSetFontWeight, uintptr(r.weight), textRange(pos, n))
		}
		pos += n
	}
	comCall(g.rt, rtDrawTextLayout, pt2(snap(x), snap(y)), l, g.color(def), 2)
	comRelease(l)
}

// measureRuns returns the size of rich text laid out in width w (wrapping when wrap).
func (g *gfx) measureRuns(rs []textRun, f fontSpec, w float32, wrap bool) (float32, float32) {
	s := ""
	for _, r := range rs {
		s += r.s
	}
	l := g.layout(s, f, w, 100000, textOpts{wrap: wrap})
	if l == 0 {
		return 0, 0
	}
	pos := 0
	for _, r := range rs {
		u, _ := windows.UTF16FromString(r.s)
		n := len(u) - 1
		if r.weight != 0 && r.weight != f.weight {
			comCall(l, tlSetFontWeight, uintptr(r.weight), textRange(pos, n))
		}
		pos += n
	}
	var m dwTextMetrics
	comCall(l, tlGetMetrics, uintptr(unsafe.Pointer(&m)))
	comRelease(l)
	return m.widthTrailing, m.height
}

func (g *gfx) measure(s string, f fontSpec, w float32, wrap bool) (float32, float32) {
	return g.measureRuns([]textRun{{s: s}}, f, w, wrap)
}

// caretX is where the caret goes before UTF-16 index i of a one-line text.
func (g *gfx) caretX(s string, f fontSpec, i int) float32 {
	l := g.layout(s, f, 100000, 1000, textOpts{})
	if l == 0 {
		return 0
	}
	var x, y float32
	var m dwHitMetrics
	comCall(l, tlHitTestTextPosition, uintptr(i), 0, uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y)), uintptr(unsafe.Pointer(&m)))
	comRelease(l)
	return x
}

// indexAt is the UTF-16 caret index nearest to x in a one-line text.
func (g *gfx) indexAt(s string, f fontSpec, x float32) int {
	l := g.layout(s, f, 100000, 1000, textOpts{})
	if l == 0 {
		return 0
	}
	var trailing, inside int32
	var m dwHitMetrics
	comCall(l, tlHitTestPoint, f32(x), f32(1), uintptr(unsafe.Pointer(&trailing)), uintptr(unsafe.Pointer(&inside)), uintptr(unsafe.Pointer(&m)))
	comRelease(l)
	i := int(m.pos)
	if trailing != 0 {
		i += int(m.length)
	}
	return i
}

// glyph draws one icon-font character centred at (cx, cy).
func (g *gfx) glyph(code rune, size, cx, cy float32, c rgba) {
	box := size * g.scale * 2
	g.text(string(code), fontSpec{size, 400, 1}, cx-box/2, cy-box/2, box, box, c, textOpts{align: 1, vcenter: true})
}

// ---- images ----

// image draws a picture (made once per key and size by mk, straight-alpha NRGBA at exactly w×h
// device pixels) at (x, y).
func (g *gfx) image(key string, w, h int, x, y float32, opacity float32, mk func() *image.NRGBA) bool {
	if !g.on() {
		return true
	}
	b, ok := g.bitmaps[key]
	if !ok {
		img := mk()
		if img == nil {
			return false
		}
		// premultiplied BGRA
		px := make([]byte, w*h*4)
		for yy := 0; yy < h && yy < img.Rect.Dy(); yy++ {
			for xx := 0; xx < w && xx < img.Rect.Dx(); xx++ {
				i := img.PixOffset(img.Rect.Min.X+xx, img.Rect.Min.Y+yy)
				a := uint32(img.Pix[i+3])
				o := (yy*w + xx) * 4
				px[o+0] = byte(uint32(img.Pix[i+2]) * a / 255)
				px[o+1] = byte(uint32(img.Pix[i+1]) * a / 255)
				px[o+2] = byte(uint32(img.Pix[i+0]) * a / 255)
				px[o+3] = byte(a)
			}
		}
		props := d2dBitmapProps{format: 87, alpha: 1, dpiX: 96, dpiY: 96}
		comCall(g.rt, rtCreateBitmap, uintptr(uint32(w))|uintptr(uint32(h))<<32, uintptr(unsafe.Pointer(&px[0])), uintptr(w*4), uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&b)))
		g.bitmaps[key] = b
	}
	if b == 0 {
		return false
	}
	dst := d2dRect{snap(x), snap(y), snap(x) + float32(w), snap(y) + float32(h)}
	comCall(g.rt, rtDrawBitmap, b, uintptr(unsafe.Pointer(&dst)), f32(opacity), 0, 0) // nearest: it is already the right size
	return true
}

// shrink scales an image to w×h with an area average (for the device pictures).
func shrink(src image.Image, w, h int) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	for y := 0; y < h; y++ {
		y0, y1 := y*sh/h, (y+1)*sh/h
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < w; x++ {
			x0, x1 := x*sw/w, (x+1)*sw/w
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, gg, bb, a, n float64
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					cr, cg, cb, ca := src.At(b.Min.X+xx, b.Min.Y+yy).RGBA() // premultiplied, 16-bit
					r += float64(cr)
					gg += float64(cg)
					bb += float64(cb)
					a += float64(ca)
					n++
				}
			}
			if a == 0 {
				continue
			}
			i := out.PixOffset(x, y)
			out.Pix[i+0] = byte(r / a * 255)
			out.Pix[i+1] = byte(gg / a * 255)
			out.Pix[i+2] = byte(bb / a * 255)
			out.Pix[i+3] = byte(a / n / 257)
		}
	}
	return out
}
