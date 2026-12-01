//go:build windows && amd64

package main

// Direct2D and DirectWrite, called straight through their COM vtables (no cgo). Method indexes
// follow the declaration order in d2d1.h and dwrite.h, counting IUnknown's three methods first.
// Floats go as their bit patterns: Go's Windows syscall path loads the first four arguments into
// both the integer and the XMM registers, and later ones go on the stack, as the x64 ABI expects.
// Structs of 8 bytes (a point, a size, a text range) go by value in one register.

import (
	"math"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	pD2D1CreateFactory   = windows.NewLazySystemDLL("d2d1.dll").NewProc("D2D1CreateFactory")
	pDWriteCreateFactory = windows.NewLazySystemDLL("dwrite.dll").NewProc("DWriteCreateFactory")

	iidD2DFactory = windows.GUID{Data1: 0x06152247, Data2: 0x6f50, Data3: 0x465a, Data4: [8]byte{0x92, 0x45, 0x11, 0x8b, 0xfd, 0x3b, 0x60, 0x07}}
	iidDWFactory  = windows.GUID{Data1: 0xb859ee5a, Data2: 0xd838, Data3: 0x4b5b, Data4: [8]byte{0xa2, 0xe8, 0x1a, 0xdc, 0x7d, 0x93, 0xdb, 0x48}}
)

// comCall calls method idx of a COM interface pointer.
func comCall(obj uintptr, idx int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(at(obj))
	fn := *(*uintptr)(at(vtbl + uintptr(idx)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

func comRelease(obj uintptr) {
	if obj != 0 {
		comCall(obj, 2)
	}
}

func f32(v float32) uintptr { return uintptr(math.Float32bits(v)) }

// pt2 is a D2D1_POINT_2F passed by value.
func pt2(x, y float32) uintptr {
	return uintptr(math.Float32bits(x)) | uintptr(math.Float32bits(y))<<32
}

// textRange is a DWRITE_TEXT_RANGE passed by value.
func textRange(start, n int) uintptr { return uintptr(uint32(start)) | uintptr(uint32(n))<<32 }

type d2dColor struct{ r, g, b, a float32 }
type d2dRect struct{ l, t, r, b float32 }
type d2dRoundRect struct {
	rect   d2dRect
	rx, ry float32
}
type d2dEllipse struct{ x, y, rx, ry float32 }
type d2dRTProps struct {
	typ, format, alpha uint32
	dpiX, dpiY         float32
	usage, minLevel    uint32
}
type d2dBitmapProps struct {
	format, alpha uint32
	dpiX, dpiY    float32
}
type dwTextMetrics struct {
	left, top, width, widthTrailing, height, layoutWidth, layoutHeight float32
	maxBidi, lineCount                                                 uint32
}
type dwHitMetrics struct {
	pos, length              uint32
	left, top, width, height float32
	bidi                     uint32
	isText, isTrimmed        int32
}
type dwTrimming struct{ granularity, delimiter, delimiterCount uint32 }

// vtable indexes
const (
	// ID2D1Factory
	d2fCreateDCRenderTarget = 16
	// ID2D1RenderTarget
	rtCreateBitmap          = 4
	rtCreateSolidColorBrush = 8
	rtDrawLine              = 15
	rtFillRectangle         = 17
	rtDrawRoundedRectangle  = 18
	rtFillRoundedRectangle  = 19
	rtDrawEllipse           = 20
	rtFillEllipse           = 21
	rtDrawBitmap            = 26
	rtDrawTextLayout        = 28
	rtSetTextAntialiasMode  = 34
	rtSetTextRenderingParam = 36
	rtPushAxisAlignedClip   = 45
	rtPopAxisAlignedClip    = 46
	rtClear                 = 47
	rtBeginDraw             = 48
	rtEndDraw               = 49
	rtBindDC                = 57 // ID2D1DCRenderTarget
	// ID2D1SolidColorBrush
	brSetColor = 8
	// IDWriteFactory
	dwGetSystemFontCollection = 3
	dwCreateRenderingParams   = 10
	dwCreateTextFormat        = 15
	dwCreateTextLayout        = 18
	dwCreateEllipsisSign      = 20
	// IDWriteFontCollection
	fcFindFamilyName = 5
	// IDWriteTextFormat / IDWriteTextLayout
	tfSetTextAlignment      = 3
	tfSetParagraphAlignment = 4
	tfSetWordWrapping       = 5
	tfSetTrimming           = 9
	tlSetFontWeight         = 32
	tlSetDrawingEffect      = 38
	tlGetMetrics            = 60
	tlHitTestPoint          = 64
	tlHitTestTextPosition   = 65
)
