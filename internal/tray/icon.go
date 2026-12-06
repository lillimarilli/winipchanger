package tray

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modGdi32             = windows.NewLazySystemDLL("gdi32.dll")
	procCreateDIBSection = modGdi32.NewProc("CreateDIBSection")
	procCreateBitmap     = modGdi32.NewProc("CreateBitmap")
	procDeleteObject     = modGdi32.NewProc("DeleteObject")

	modUser32              = windows.NewLazySystemDLL("user32.dll")
	procCreateIconIndirect = modUser32.NewProc("CreateIconIndirect")
	procDestroyIcon        = modUser32.NewProc("DestroyIcon")
)

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type iconInfo struct {
	fIcon    int32
	xHotspot uint32
	yHotspot uint32
	hbmMask  uintptr
	hbmColor uintptr
}

// IconState indicates the visual status dot on the tray icon.
type IconState int

const (
	IconStateDHCP IconState = iota
	IconStateStaticActive
	IconStateOffline
)

// RenderIconImage draws a crisp anti-aliased flat network switcher icon at size x size.
func RenderIconImage(size int, state IconState) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	s := float64(size)

	// Accent & dot colors
	accent := color.NRGBA{56, 189, 248, 255} // #38BDF8
	var dotColor color.NRGBA
	switch state {
	case IconStateStaticActive:
		dotColor = color.NRGBA{52, 211, 153, 255} // Emerald green
		accent = color.NRGBA{52, 211, 153, 255}
	case IconStateOffline:
		dotColor = color.NRGBA{148, 163, 184, 255} // Muted slate
	default:
		dotColor = color.NRGBA{56, 189, 248, 255} // Sky blue (DHCP)
	}

	bgTop := color.NRGBA{38, 42, 48, 255}
	bgBot := color.NRGBA{26, 29, 34, 255}
	borderCol := color.NRGBA{75, 85, 99, 255}
	fgWhite := color.NRGBA{248, 250, 252, 255}

	// Helper: signed distance to rounded box centered at (cx, cy) with half-extents (hx, hy) and radius r
	sdRoundBox := func(px, py, cx, cy, hx, hy, r float64) float64 {
		dx := math.Abs(px-cx) - hx + r
		dy := math.Abs(py-cy) - hy + r
		outside := math.Hypot(math.Max(dx, 0), math.Max(dy, 0))
		inside := math.Min(math.Max(dx, dy), 0)
		return outside + inside - r
	}

	// Helper: distance to line segment
	sdSegment := func(px, py, ax, ay, bx, by float64) float64 {
		pax, pay := px-ax, py-ay
		bax, bay := bx-ax, by-ay
		h := (pax*bax + pay*bay) / (bax*bax + bay*bay)
		if h < 0 {
			h = 0
		} else if h > 1 {
			h = 1
		}
		return math.Hypot(pax-bax*h, pay-bay*h)
	}

	blendOver := func(dst, src color.NRGBA, cov float64) color.NRGBA {
		if cov <= 0 {
			return dst
		}
		if cov > 1 {
			cov = 1
		}
		sa := (float64(src.A) / 255.0) * cov
		da := float64(dst.A) / 255.0
		outA := sa + da*(1-sa)
		if outA <= 1e-6 {
			return color.NRGBA{}
		}
		r := (float64(src.R)*sa + float64(dst.R)*da*(1-sa)) / outA
		g := (float64(src.G)*sa + float64(dst.G)*da*(1-sa)) / outA
		b := (float64(src.B)*sa + float64(dst.B)*da*(1-sa)) / outA
		return color.NRGBA{
			R: uint8(math.Min(255, math.Max(0, r+0.5))),
			G: uint8(math.Min(255, math.Max(0, g+0.5))),
			B: uint8(math.Min(255, math.Max(0, b+0.5))),
			A: uint8(math.Min(255, math.Max(0, outA*255+0.5))),
		}
	}

	aaCov := func(dist float64) float64 {
		return math.Max(0, math.Min(1, 0.5-dist))
	}

	pad := s * 0.06
	half := s*0.5 - pad
	rad := s * 0.22
	stroke := math.Max(1.25, s*0.085)

	// Dot geometry (bottom right)
	dotX, dotY := s*0.77, s*0.77
	dotR := s * 0.175
	dotCutR := dotR + math.Max(1.0, s*0.055)

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			var pix color.NRGBA

			// 1. Rounded flat dark square background + 1px border
			dBox := sdRoundBox(px, py, s*0.5, s*0.5, half, half, rad)
			if cov := aaCov(dBox); cov > 0 {
				t := py / s
				bg := color.NRGBA{
					R: uint8(float64(bgTop.R)*(1-t) + float64(bgBot.R)*t),
					G: uint8(float64(bgTop.G)*(1-t) + float64(bgBot.G)*t),
					B: uint8(float64(bgTop.B)*(1-t) + float64(bgBot.B)*t),
					A: 255,
				}
				pix = blendOver(pix, bg, cov)
				// Subtle border ring
				borderCov := aaCov(math.Abs(dBox+0.5) - 0.65)
				pix = blendOver(pix, borderCol, borderCov*cov*0.75)
			}

			// 2. Crisp two-way network switch arrows / IP nodes inside badge
			// Top arrow pointing right (accent color)
			yTop := s * 0.36
			dLine1 := sdSegment(px, py, s*0.24, yTop, s*0.72, yTop) - stroke*0.5
			dHead1a := sdSegment(px, py, s*0.57, yTop-s*0.13, s*0.73, yTop) - stroke*0.5
			dHead1b := sdSegment(px, py, s*0.57, yTop+s*0.13, s*0.73, yTop) - stroke*0.5
			dTopArrow := math.Min(dLine1, math.Min(dHead1a, dHead1b))
			pix = blendOver(pix, accent, aaCov(dTopArrow))

			// Bottom arrow pointing left (crisp white)
			yBot := s * 0.62
			dLine2 := sdSegment(px, py, s*0.27, yBot, s*0.66, yBot) - stroke*0.5
			dHead2a := sdSegment(px, py, s*0.42, yBot-s*0.13, s*0.26, yBot) - stroke*0.5
			dHead2b := sdSegment(px, py, s*0.42, yBot+s*0.13, s*0.26, yBot) - stroke*0.5
			dBotArrow := math.Min(dLine2, math.Min(dHead2a, dHead2b))
			pix = blendOver(pix, fgWhite, aaCov(dBotArrow))

			// 3. Status dot in bottom-right corner with dark cutout ring
			dDot := math.Hypot(px-dotX, py-dotY)
			if cutCov := aaCov(dDot - dotCutR); cutCov > 0 {
				pix = blendOver(pix, color.NRGBA{20, 22, 26, 255}, cutCov)
			}
			if dotCov := aaCov(dDot - dotR); dotCov > 0 {
				pix = blendOver(pix, dotColor, dotCov)
			}

			img.SetNRGBA(x, y, pix)
		}
	}
	return img
}

// CreateHICON converts an NRGBA image into a Win32 HICON handle.
func CreateHICON(img *image.NRGBA) uintptr {
	w := img.Bounds().Dx()
	h := img.Bounds().Dy()

	bih := bitmapInfoHeader{
		biSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		biWidth:       int32(w),
		biHeight:      -int32(h), // top-down DIB
		biPlanes:      1,
		biBitCount:    32,
		biCompression: 0, // BI_RGB
	}

	var bits unsafe.Pointer
	hbmColor, _, _ := procCreateDIBSection.Call(
		0,
		uintptr(unsafe.Pointer(&bih)),
		0,
		uintptr(unsafe.Pointer(&bits)),
		0,
		0,
	)
	if hbmColor == 0 || bits == nil {
		return 0
	}
	defer procDeleteObject.Call(hbmColor)

	// Premultiplied BGRA for 32-bit alpha HICON
	dst := unsafe.Slice((*byte)(bits), w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := img.NRGBAAt(x, y)
			idx := (y*w + x) * 4
			a := uint16(c.A)
			dst[idx+0] = byte((uint16(c.B)*a + 127) / 255)
			dst[idx+1] = byte((uint16(c.G)*a + 127) / 255)
			dst[idx+2] = byte((uint16(c.R)*a + 127) / 255)
			dst[idx+3] = c.A
		}
	}

	// 1-bit mask bitmap
	maskStride := ((w + 15) / 16) * 2
	maskBytes := make([]byte, maskStride*h)
	hbmMask, _, _ := procCreateBitmap.Call(
		uintptr(w),
		uintptr(h),
		1,
		1,
		uintptr(unsafe.Pointer(&maskBytes[0])),
	)
	if hbmMask == 0 {
		return 0
	}
	defer procDeleteObject.Call(hbmMask)

	ii := iconInfo{
		fIcon:    1,
		hbmMask:  hbmMask,
		hbmColor: hbmColor,
	}
	hIcon, _, _ := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	return hIcon
}

func DestroyHICON(hIcon uintptr) {
	if hIcon != 0 {
		procDestroyIcon.Call(hIcon)
	}
}

// WriteICOFile generates a multi-resolution .ico file (16, 32, 48, 256 px PNG entries) for embedding into the .exe.
func WriteICOFile(path string) error {
	sizes := []int{16, 32, 48, 256}
	pngBlobs := make([][]byte, len(sizes))
	for i, sz := range sizes {
		img := RenderIconImage(sz, IconStateDHCP)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return err
		}
		pngBlobs[i] = buf.Bytes()
	}

	var out bytes.Buffer
	// ICONDIR header (6 bytes)
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))
	_ = binary.Write(&out, binary.LittleEndian, uint16(1)) // 1 = ICO
	_ = binary.Write(&out, binary.LittleEndian, uint16(len(sizes)))

	offset := uint32(6 + 16*len(sizes))
	for i, sz := range sizes {
		wByte := uint8(sz)
		if sz >= 256 {
			wByte = 0
		}
		out.WriteByte(wByte) // width
		out.WriteByte(wByte) // height
		out.WriteByte(0)     // palette
		out.WriteByte(0)     // reserved
		_ = binary.Write(&out, binary.LittleEndian, uint16(1))                  // color planes
		_ = binary.Write(&out, binary.LittleEndian, uint16(32))                 // bpp
		_ = binary.Write(&out, binary.LittleEndian, uint32(len(pngBlobs[i])))   // size
		_ = binary.Write(&out, binary.LittleEndian, offset)                     // offset
		offset += uint32(len(pngBlobs[i]))
	}
	for _, blob := range pngBlobs {
		out.Write(blob)
	}
	return os.WriteFile(path, out.Bytes(), 0644)
}
