package tray

import (
	"strconv"
	"strings"
	"unsafe"

	"winipchanger/internal/theme"

	"golang.org/x/sys/windows"
)

var (
	modDwmapi                  = windows.NewLazySystemDLL("dwmapi.dll")
	procDwmSetWindowAttribute  = modDwmapi.NewProc("DwmSetWindowAttribute")

	procRegisterClassExW       = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW        = modUser32.NewProc("CreateWindowExW")
	procDefWindowProcW         = modUser32.NewProc("DefWindowProcW")
	procShowWindow             = modUser32.NewProc("ShowWindow")
	procSetWindowPos           = modUser32.NewProc("SetWindowPos")
	procSetForegroundWindow    = modUser32.NewProc("SetForegroundWindow")
	procInvalidateRect         = modUser32.NewProc("InvalidateRect")
	procBeginPaint             = modUser32.NewProc("BeginPaint")
	procEndPaint               = modUser32.NewProc("EndPaint")
	procFillRect               = modUser32.NewProc("FillRect")
	procDrawTextW              = modUser32.NewProc("DrawTextW")
	procLoadCursorW            = modUser32.NewProc("LoadCursorW")
	procSetCursor              = modUser32.NewProc("SetCursor")
	procTrackMouseEvent        = modUser32.NewProc("TrackMouseEvent")
	procMonitorFromPoint       = modUser32.NewProc("MonitorFromPoint")
	procGetMonitorInfoW        = modUser32.NewProc("GetMonitorInfoW")
	procGetDpiForSystem        = modUser32.NewProc("GetDpiForSystem")
	procGetClientRect          = modUser32.NewProc("GetClientRect")
	procMessageBoxW            = modUser32.NewProc("MessageBoxW")

	procCreateCompatibleDC     = modGdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = modGdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = modGdi32.NewProc("SelectObject")
	procDeleteDC               = modGdi32.NewProc("DeleteDC")
	procBitBlt                 = modGdi32.NewProc("BitBlt")
	procCreateSolidBrush       = modGdi32.NewProc("CreateSolidBrush")
	procCreatePen              = modGdi32.NewProc("CreatePen")
	procRoundRect              = modGdi32.NewProc("RoundRect")
	procEllipse                = modGdi32.NewProc("Ellipse")
	procSetBkMode              = modGdi32.NewProc("SetBkMode")
	procSetTextColor           = modGdi32.NewProc("SetTextColor")
	procCreateFontW            = modGdi32.NewProc("CreateFontW")
	procGetStockObject         = modGdi32.NewProc("GetStockObject")
)

const (
	wsPopup         = 0x80000000
	wsExTopmost     = 0x00000008
	wsExToolWindow  = 0x00000080

	wmPaint         = 0x000F
	wmEraseBkgnd    = 0x0014
	wmActivate      = 0x0006
	wmKeyDown       = 0x0100
	wmMouseMove     = 0x0200
	wmLButtonUp     = 0x0202
	wmMouseLeave    = 0x02A3
	wmMouseWheel    = 0x020A

	waInactive      = 0
	vkEscape        = 0x1B
	swHide          = 0
	swShow          = 5
	swpShowWindow   = 0x0040
	swpNoZOrder     = 0x0004
	srccopy         = 0x00CC0020
	transparentBk   = 1
	psSolid         = 0
	nullPen         = 8

	dtLeft          = 0x0000
	dtCenter        = 0x0001
	dtRight         = 0x0002
	dtVCenter       = 0x0004
	dtSingleLine    = 0x0020
	dtEndEllipsis   = 0x8000
	dtNoPrefix      = 0x0800

	idcArrow        = 32512
	idcHand         = 32649
	tmeLeave        = 0x00000002
	monitorDefaultNearest = 2

	dwmwaUseImmersiveDarkMode   = 20
	dwmwaWindowCornerPreference = 33
	dwmwaBorderColor            = 34
	dwmwcpRound                 = 2
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type winPoint struct {
	X, Y int32
}

type paintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     winRect
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

type monitorInfo struct {
	cbSize    uint32
	rcMonitor winRect
	rcWork    winRect
	dwFlags   uint32
}

type trackMouseEventStruct struct {
	cbSize      uint32
	dwFlags     uint32
	hwndTrack   uintptr
	dwHoverTime uint32
}

// FlyoutItemKind determines how a row in the custom flat flyout is rendered.
type FlyoutItemKind int

const (
	ItemHeader FlyoutItemKind = iota
	ItemSection
	ItemSeparator
	ItemAdapterStatus
	ItemProfileSwitch
	ItemAction
	ItemProfileAdmin // Row with primary click (Edit) and secondary right button (Delete)
	ItemStatusBanner
)

type FlyoutItem struct {
	Kind          FlyoutItemKind
	Title         string
	Subtitle      string
	RightBadge    string
	BadgeColor    theme.RGB
	DotColor      theme.RGB
	HasDot        bool
	Active        bool
	Clickable     bool
	DangerAction  string // e.g. "Löschen" secondary button on right
	OnClick       func()
	OnDangerClick func()

	// Computed layout bounds (in pixels)
	rect       winRect
	dangerRect winRect
}

type FlyoutWindow struct {
	hwnd          uintptr
	palette       theme.Palette
	items         []FlyoutItem
	hoverIdx      int
	hoverDanger   bool
	trackingMouse bool
	dpiScale      float64
	widthPx       int32
	heightPx      int32
}

var activeFlyout *FlyoutWindow

func newFlyoutWindow(hInstance windows.Handle) *FlyoutWindow {
	fw := &FlyoutWindow{
		hoverIdx: -1,
		dpiScale: getSystemDPIScale(),
	}
	activeFlyout = fw

	className, _ := windows.UTF16PtrFromString("WinIPChangerFlyoutClass")
	cursorArrow, _, _ := procLoadCursorW.Call(0, idcArrow)

	type wndClassExW struct {
		cbSize        uint32
		style         uint32
		lpfnWndProc   uintptr
		cbClsExtra    int32
		cbWndExtra    int32
		hInstance     windows.Handle
		hIcon         uintptr
		hCursor       uintptr
		hbrBackground uintptr
		lpszMenuName  *uint16
		lpszClassName *uint16
		hIconSm       uintptr
	}

	wc := wndClassExW{
		lpfnWndProc:   windows.NewCallback(flyoutWndProc),
		hInstance:     hInstance,
		hCursor:       cursorArrow,
		lpszClassName: className,
	}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, _ := procCreateWindowExW.Call(
		wsExTopmost|wsExToolWindow,
		uintptr(unsafe.Pointer(className)),
		0,
		wsPopup,
		0, 0, 360, 200,
		0, 0,
		uintptr(hInstance),
		0,
	)
	fw.hwnd = hwnd
	return fw
}

func getSystemDPIScale() float64 {
	if err := procGetDpiForSystem.Find(); err == nil {
		dpi, _, _ := procGetDpiForSystem.Call()
		if dpi >= 96 {
			return float64(dpi) / 96.0
		}
	}
	return 1.0
}

func (fw *FlyoutWindow) px(dip int) int32 {
	return int32(float64(dip)*fw.dpiScale + 0.5)
}

func (fw *FlyoutWindow) Hide() {
	if fw.hwnd != 0 {
		procShowWindow.Call(fw.hwnd, swHide)
	}
	fw.hoverIdx = -1
	fw.hoverDanger = false
}

func (fw *FlyoutWindow) ShowAt(anchorX, anchorY int32, widthDip int, pal theme.Palette, items []FlyoutItem) {
	fw.dpiScale = getSystemDPIScale()
	fw.palette = pal
	fw.items = items
	fw.hoverIdx = -1
	fw.hoverDanger = false

	if widthDip <= 0 {
		widthDip = 388
	}

	// Compute layout heights
	w := fw.px(widthDip)
	padX := fw.px(7)
	curY := fw.px(7)

	for i := range fw.items {
		it := &fw.items[i]
		var h int32
		switch it.Kind {
		case ItemHeader:
			h = fw.px(34)
		case ItemSection:
			h = fw.px(23)
		case ItemSeparator:
			h = fw.px(9)
		case ItemProfileSwitch, ItemAdapterStatus:
			if it.Subtitle != "" {
				h = fw.px(48)
			} else {
				h = fw.px(34)
			}
		case ItemProfileAdmin:
			h = fw.px(40)
		case ItemStatusBanner:
			h = fw.px(34)
		default: // ItemAction
			if it.Subtitle != "" {
				h = fw.px(42)
			} else {
				h = fw.px(32)
			}
		}
		it.rect = winRect{
			Left:   padX,
			Top:    curY,
			Right:  w - padX,
			Bottom: curY + h,
		}
		if it.Kind == ItemProfileAdmin && it.DangerAction != "" {
			btnW := fw.px(68)
			btnPadY := fw.px(7)
			it.dangerRect = winRect{
				Left:   it.rect.Right - btnW - fw.px(8),
				Top:    it.rect.Top + btnPadY,
				Right:  it.rect.Right - fw.px(8),
				Bottom: it.rect.Bottom - btnPadY,
			}
		}
		curY += h + fw.px(2)
	}
	totalH := curY + fw.px(6)
	fw.widthPx = w
	fw.heightPx = totalH

	// Apply Windows 11 DWM rounded corners, dark mode & border color
	if err := procDwmSetWindowAttribute.Find(); err == nil {
		darkVal := uint32(0)
		if pal.IsDark {
			darkVal = 1
		}
		procDwmSetWindowAttribute.Call(fw.hwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&darkVal)), 4)

		cornerPref := uint32(dwmwcpRound)
		procDwmSetWindowAttribute.Call(fw.hwnd, dwmwaWindowCornerPreference, uintptr(unsafe.Pointer(&cornerPref)), 4)

		borderColor := pal.Border.ColorRef()
		procDwmSetWindowAttribute.Call(fw.hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&borderColor)), 4)
	}

	// Position cleanly inside monitor work area right above the taskbar
	posX, posY := fw.computePopupPosition(anchorX, anchorY, w, totalH)

	procSetWindowPos.Call(
		fw.hwnd,
		0,
		uintptr(posX),
		uintptr(posY),
		uintptr(w),
		uintptr(totalH),
		swpNoZOrder|swpShowWindow,
	)
	procShowWindow.Call(fw.hwnd, swShow)
	procSetForegroundWindow.Call(fw.hwnd)
	procInvalidateRect.Call(fw.hwnd, 0, 0)
}

func (fw *FlyoutWindow) computePopupPosition(ax, ay, w, h int32) (int32, int32) {
	// MonitorFromPoint takes POINT by value packed in a 64-bit uintptr on amd64
	ptPacked := uintptr(uint32(ax)) | (uintptr(uint32(ay)) << 32)
	hMon, _, _ := procMonitorFromPoint.Call(ptPacked, monitorDefaultNearest)

	mi := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	if hMon != 0 {
		procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
	}
	work := mi.rcWork
	if work.Right <= work.Left {
		work = winRect{0, 0, 1920, 1040}
	}

	margin := fw.px(10)
	x := ax - w/2
	if x+w > work.Right-margin {
		x = work.Right - w - margin
	}
	if x < work.Left+margin {
		x = work.Left + margin
	}

	// Place above cursor/taskbar by default; if taskbar is at top, place below
	y := ay - h - margin
	if y > work.Bottom-h-margin {
		y = work.Bottom - h - margin
	}
	if y < work.Top+margin {
		y = work.Top + margin
	}
	return x, y
}

func flyoutWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	fw := activeFlyout
	if fw == nil || fw.hwnd != hwnd {
		r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
		return r
	}

	switch msg {
	case wmEraseBkgnd:
		return 1

	case wmActivate:
		if (wParam & 0xFFFF) == waInactive {
			fw.Hide()
		}
		return 0

	case wmKeyDown:
		if wParam == vkEscape {
			fw.Hide()
		}
		return 0

	case wmMouseMove:
		if !fw.trackingMouse {
			tme := trackMouseEventStruct{
				cbSize:    uint32(unsafe.Sizeof(trackMouseEventStruct{})),
				dwFlags:   tmeLeave,
				hwndTrack: hwnd,
			}
			procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			fw.trackingMouse = true
		}
		mx := int32(int16(lParam & 0xFFFF))
		my := int32(int16((lParam >> 16) & 0xFFFF))
		fw.onMouseMove(mx, my)
		return 0

	case wmMouseLeave:
		fw.trackingMouse = false
		if fw.hoverIdx != -1 || fw.hoverDanger {
			fw.hoverIdx = -1
			fw.hoverDanger = false
			procInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0

	case wmLButtonUp:
		mx := int32(int16(lParam & 0xFFFF))
		my := int32(int16((lParam >> 16) & 0xFFFF))
		fw.onClick(mx, my)
		return 0

	case wmPaint:
		fw.onPaint()
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func ptInRect(x, y int32, r winRect) bool {
	return x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom
}

func (fw *FlyoutWindow) onMouseMove(mx, my int32) {
	newIdx := -1
	newDanger := false
	for i := range fw.items {
		it := &fw.items[i]
		if !it.Clickable {
			continue
		}
		if ptInRect(mx, my, it.rect) {
			newIdx = i
			if it.Kind == ItemProfileAdmin && it.DangerAction != "" && ptInRect(mx, my, it.dangerRect) {
				newDanger = true
			}
			break
		}
	}

	if newIdx != -1 {
		hand, _, _ := procLoadCursorW.Call(0, idcHand)
		procSetCursor.Call(hand)
	} else {
		arrow, _, _ := procLoadCursorW.Call(0, idcArrow)
		procSetCursor.Call(arrow)
	}

	if newIdx != fw.hoverIdx || newDanger != fw.hoverDanger {
		fw.hoverIdx = newIdx
		fw.hoverDanger = newDanger
		procInvalidateRect.Call(fw.hwnd, 0, 0)
	}
}

func (fw *FlyoutWindow) onClick(mx, my int32) {
	for i := range fw.items {
		it := fw.items[i]
		if !it.Clickable || !ptInRect(mx, my, it.rect) {
			continue
		}
		if it.Kind == ItemProfileAdmin && it.DangerAction != "" && ptInRect(mx, my, it.dangerRect) {
			fw.Hide()
			if it.OnDangerClick != nil {
				it.OnDangerClick()
			}
			return
		}
		fw.Hide()
		if it.OnClick != nil {
			it.OnClick()
		}
		return
	}
}

func createUIFont(heightPx int32, weight int32) uintptr {
	face, _ := windows.UTF16PtrFromString("Segoe UI")
	hFont, _, _ := procCreateFontW.Call(
		uintptr(int(-heightPx)), // negative = character height
		0, 0, 0,
		uintptr(weight),
		0, 0, 0,
		1, // DEFAULT_CHARSET
		0, 0,
		5, // CLEARTYPE_QUALITY
		0,
		uintptr(unsafe.Pointer(face)),
	)
	return hFont
}

func drawRoundFill(hdc uintptr, r winRect, radius int32, fill theme.RGB, hasBorder bool, border theme.RGB) {
	hBrush, _, _ := procCreateSolidBrush.Call(uintptr(fill.ColorRef()))
	defer procDeleteObject.Call(hBrush)

	var hPen uintptr
	var freePen bool
	if hasBorder {
		hPen, _, _ = procCreatePen.Call(psSolid, 1, uintptr(border.ColorRef()))
		freePen = true
	} else {
		hPen, _, _ = procGetStockObject.Call(nullPen)
	}
	if freePen {
		defer procDeleteObject.Call(hPen)
	}

	oldBrush, _, _ := procSelectObject.Call(hdc, hBrush)
	oldPen, _, _ := procSelectObject.Call(hdc, hPen)
	procRoundRect.Call(hdc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom), uintptr(radius), uintptr(radius))
	procSelectObject.Call(hdc, oldBrush)
	procSelectObject.Call(hdc, oldPen)
}

func drawCircle(hdc uintptr, cx, cy, rad int32, col theme.RGB) {
	hBrush, _, _ := procCreateSolidBrush.Call(uintptr(col.ColorRef()))
	defer procDeleteObject.Call(hBrush)
	hPen, _, _ := procGetStockObject.Call(nullPen)
	oldB, _, _ := procSelectObject.Call(hdc, hBrush)
	oldP, _, _ := procSelectObject.Call(hdc, hPen)
	procEllipse.Call(hdc, uintptr(cx-rad), uintptr(cy-rad), uintptr(cx+rad), uintptr(cy+rad))
	procSelectObject.Call(hdc, oldB)
	procSelectObject.Call(hdc, oldP)
}

func drawTextStr(hdc uintptr, text string, r winRect, col theme.RGB, flags uint32) {
	if text == "" {
		return
	}
	u16, _ := windows.UTF16FromString(text)
	if len(u16) <= 1 {
		return
	}
	procSetTextColor.Call(hdc, uintptr(col.ColorRef()))
	rc := r
	procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)-1), uintptr(unsafe.Pointer(&rc)), uintptr(flags|dtNoPrefix))
}

func (fw *FlyoutWindow) onPaint() {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(fw.hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	defer procEndPaint.Call(fw.hwnd, uintptr(unsafe.Pointer(&ps)))

	var rcClient winRect
	procGetClientRect.Call(fw.hwnd, uintptr(unsafe.Pointer(&rcClient)))
	w := rcClient.Right - rcClient.Left
	h := rcClient.Bottom - rcClient.Top

	// Off-screen double buffer
	memDC, _, _ := procCreateCompatibleDC.Call(hdc)
	defer procDeleteDC.Call(memDC)
	memBmp, _, _ := procCreateCompatibleBitmap.Call(hdc, uintptr(w), uintptr(h))
	defer procDeleteObject.Call(memBmp)
	oldBmp, _, _ := procSelectObject.Call(memDC, memBmp)
	defer procSelectObject.Call(memDC, oldBmp)

	pal := fw.palette
	bgBrush, _, _ := procCreateSolidBrush.Call(uintptr(pal.Bg.ColorRef()))
	procFillRect.Call(memDC, uintptr(unsafe.Pointer(&rcClient)), bgBrush)
	procDeleteObject.Call(bgBrush)

	// Fallback 1px frame in case DWM border attribute isn't active
	drawRoundFill(memDC, rcClient, fw.px(8), pal.Bg, true, pal.Border)

	procSetBkMode.Call(memDC, transparentBk)

	fontHeader := createUIFont(fw.px(14), 600)
	fontSection := createUIFont(fw.px(11), 600)
	fontTitle := createUIFont(fw.px(13), 600)
	fontAction := createUIFont(fw.px(13), 400)
	fontSub := createUIFont(fw.px(11), 400)
	fontBadge := createUIFont(fw.px(11), 600)
	defer func() {
		procDeleteObject.Call(fontHeader)
		procDeleteObject.Call(fontSection)
		procDeleteObject.Call(fontTitle)
		procDeleteObject.Call(fontAction)
		procDeleteObject.Call(fontSub)
		procDeleteObject.Call(fontBadge)
	}()

	rad := fw.px(6)

	for i := range fw.items {
		it := &fw.items[i]
		r := it.rect
		hovered := (i == fw.hoverIdx)

		switch it.Kind {
		case ItemHeader:
			procSelectObject.Call(memDC, fontHeader)
			txtR := winRect{r.Left + fw.px(10), r.Top, r.Right - fw.px(90), r.Bottom}
			drawTextStr(memDC, it.Title, txtR, pal.TextPrimary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

			if it.RightBadge != "" {
				pillW := fw.px(78)
				pillH := fw.px(20)
				cy := (r.Top + r.Bottom) / 2
				pillR := winRect{r.Right - pillW - fw.px(8), cy - pillH/2, r.Right - fw.px(8), cy + pillH/2}
				pillBg := pal.BgElevated.Blend(it.BadgeColor, 0.22)
				drawRoundFill(memDC, pillR, fw.px(10), pillBg, true, it.BadgeColor)
				procSelectObject.Call(memDC, fontBadge)
				drawTextStr(memDC, it.RightBadge, pillR, it.BadgeColor, dtCenter|dtVCenter|dtSingleLine)
			}

		case ItemSection:
			procSelectObject.Call(memDC, fontSection)
			txtR := winRect{r.Left + fw.px(10), r.Top + fw.px(4), r.Right - fw.px(10), r.Bottom}
			drawTextStr(memDC, strings.ToUpper(it.Title), txtR, pal.TextMuted, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

		case ItemSeparator:
			midY := (r.Top + r.Bottom) / 2
			lineR := winRect{r.Left + fw.px(8), midY, r.Right - fw.px(8), midY + 1}
			divBrush, _, _ := procCreateSolidBrush.Call(uintptr(pal.Divider.ColorRef()))
			procFillRect.Call(memDC, uintptr(unsafe.Pointer(&lineR)), divBrush)
			procDeleteObject.Call(divBrush)

		case ItemStatusBanner:
			bannerBg := pal.BgElevated.Blend(it.DotColor, 0.14)
			drawRoundFill(memDC, r, rad, bannerBg, true, pal.Border)
			leftX := r.Left + fw.px(12)
			if it.HasDot {
				cy := (r.Top + r.Bottom) / 2
				drawCircle(memDC, leftX+fw.px(3), cy, fw.px(4), it.DotColor)
				leftX += fw.px(14)
			}
			procSelectObject.Call(memDC, fontSub)
			txtR := winRect{leftX, r.Top, r.Right - fw.px(10), r.Bottom}
			drawTextStr(memDC, it.Title, txtR, pal.TextPrimary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

		case ItemAdapterStatus, ItemProfileSwitch:
			if it.Active {
				bg := pal.BgActive
				if hovered {
					bg = pal.BgActive.Blend(pal.AccentLight, 0.12)
				}
				drawRoundFill(memDC, r, rad, bg, true, pal.Accent)
			} else if hovered {
				drawRoundFill(memDC, r, rad, pal.BgHover, false, pal.Border)
			} else if it.Kind == ItemAdapterStatus {
				drawRoundFill(memDC, r, rad, pal.BgElevated, false, pal.Border)
			}

			leftX := r.Left + fw.px(12)
			if it.HasDot {
				cy := r.Top + fw.px(17)
				if it.Subtitle == "" {
					cy = (r.Top + r.Bottom) / 2
				}
				drawCircle(memDC, leftX+fw.px(3), cy, fw.px(5), it.DotColor)
				leftX += fw.px(16)
			}

			rightLimit := r.Right - fw.px(10)
			if it.RightBadge != "" {
				badgeW := fw.px(66)
				badgeH := fw.px(20)
				cy := (r.Top + r.Bottom) / 2
				bRect := winRect{r.Right - badgeW - fw.px(8), cy - badgeH/2, r.Right - fw.px(8), cy + badgeH/2}
				bBg := pal.BgElevated.Blend(it.BadgeColor, 0.20)
				drawRoundFill(memDC, bRect, fw.px(8), bBg, false, it.BadgeColor)
				procSelectObject.Call(memDC, fontBadge)
				drawTextStr(memDC, it.RightBadge, bRect, it.BadgeColor, dtCenter|dtVCenter|dtSingleLine)
				rightLimit = bRect.Left - fw.px(6)
			}

			if it.Subtitle != "" {
				procSelectObject.Call(memDC, fontTitle)
				tRect := winRect{leftX, r.Top + fw.px(5), rightLimit, r.Top + fw.px(25)}
				drawTextStr(memDC, it.Title, tRect, pal.TextPrimary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

				procSelectObject.Call(memDC, fontSub)
				sRect := winRect{leftX, r.Top + fw.px(25), rightLimit, r.Bottom - fw.px(4)}
				drawTextStr(memDC, it.Subtitle, sRect, pal.TextSecondary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
			} else {
				procSelectObject.Call(memDC, fontAction)
				tRect := winRect{leftX, r.Top, rightLimit, r.Bottom}
				drawTextStr(memDC, it.Title, tRect, pal.TextPrimary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
			}

		case ItemProfileAdmin:
			if hovered && !fw.hoverDanger {
				drawRoundFill(memDC, r, rad, pal.BgHover, false, pal.Border)
			} else {
				drawRoundFill(memDC, r, rad, pal.BgElevated, false, pal.Border)
			}

			leftX := r.Left + fw.px(12)
			if it.HasDot {
				cy := (r.Top + r.Bottom) / 2
				drawCircle(memDC, leftX+fw.px(3), cy, fw.px(5), it.DotColor)
				leftX += fw.px(16)
			}

			rightLimit := r.Right - fw.px(10)
			if it.DangerAction != "" {
				dBg := pal.Bg
				dCol := pal.TextSecondary
				hasB := true
				bCol := pal.Border
				if hovered && fw.hoverDanger {
					dBg = pal.Bg.Blend(pal.Danger, 0.25)
					dCol = pal.Danger
					bCol = pal.Danger
				}
				drawRoundFill(memDC, it.dangerRect, fw.px(5), dBg, hasB, bCol)
				procSelectObject.Call(memDC, fontBadge)
				drawTextStr(memDC, it.DangerAction, it.dangerRect, dCol, dtCenter|dtVCenter|dtSingleLine)
				rightLimit = it.dangerRect.Left - fw.px(8)
			}

			procSelectObject.Call(memDC, fontTitle)
			tRect := winRect{leftX, r.Top + fw.px(4), rightLimit, r.Top + fw.px(23)}
			drawTextStr(memDC, it.Title, tRect, pal.TextPrimary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

			procSelectObject.Call(memDC, fontSub)
			sRect := winRect{leftX, r.Top + fw.px(22), rightLimit, r.Bottom - fw.px(3)}
			drawTextStr(memDC, it.Subtitle, sRect, pal.TextSecondary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

		default: // ItemAction
			if hovered {
				drawRoundFill(memDC, r, rad, pal.BgHover, false, pal.Border)
			}
			leftX := r.Left + fw.px(12)
			rightLimit := r.Right - fw.px(10)

			if it.RightBadge != "" {
				badgeW := fw.px(64)
				bRect := winRect{r.Right - badgeW - fw.px(8), r.Top, r.Right - fw.px(8), r.Bottom}
				procSelectObject.Call(memDC, fontBadge)
				drawTextStr(memDC, it.RightBadge, bRect, it.BadgeColor, dtRight|dtVCenter|dtSingleLine)
				rightLimit = bRect.Left - fw.px(6)
			}

			if it.Subtitle != "" {
				procSelectObject.Call(memDC, fontAction)
				tRect := winRect{leftX, r.Top + fw.px(4), rightLimit, r.Top + fw.px(24)}
				drawTextStr(memDC, it.Title, tRect, pal.TextPrimary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
				procSelectObject.Call(memDC, fontSub)
				sRect := winRect{leftX, r.Top + fw.px(23), rightLimit, r.Bottom - fw.px(3)}
				drawTextStr(memDC, it.Subtitle, sRect, pal.TextSecondary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
			} else {
				procSelectObject.Call(memDC, fontAction)
				col := pal.TextPrimary
				if it.HasDot {
					col = it.DotColor
				}
				tRect := winRect{leftX, r.Top, rightLimit, r.Bottom}
				drawTextStr(memDC, it.Title, tRect, col, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
			}
		}
	}

	procBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), memDC, 0, 0, srccopy)
}

// ParseHexColor converts "#RRGGBB" into theme.RGB.
func ParseHexColor(hexStr string, fallback theme.RGB) theme.RGB {
	s := strings.TrimPrefix(strings.TrimSpace(hexStr), "#")
	if len(s) != 6 {
		return fallback
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return fallback
	}
	return theme.RGB{
		R: uint8((v >> 16) & 0xFF),
		G: uint8((v >> 8) & 0xFF),
		B: uint8(v & 0xFF),
	}
}

// ConfirmBox shows a native Windows confirmation dialog.
func ConfirmBox(owner uintptr, title, text string) bool {
	tPtr, _ := windows.UTF16PtrFromString(title)
	mPtr, _ := windows.UTF16PtrFromString(text)
	// MB_YESNO (0x04) | MB_ICONQUESTION (0x20) | MB_SETFOREGROUND (0x10000)
	ret, _, _ := procMessageBoxW.Call(owner, uintptr(unsafe.Pointer(mPtr)), uintptr(unsafe.Pointer(tPtr)), 0x00010024)
	return ret == 6 // IDYES
}

// InfoBox shows a native Windows info/error message box.
func InfoBox(owner uintptr, title, text string, isError bool) {
	tPtr, _ := windows.UTF16PtrFromString(title)
	mPtr, _ := windows.UTF16PtrFromString(text)
	flags := uintptr(0x00010040) // MB_ICONINFORMATION
	if isError {
		flags = 0x00010010 // MB_ICONERROR
	}
	procMessageBoxW.Call(owner, uintptr(unsafe.Pointer(mPtr)), uintptr(unsafe.Pointer(tPtr)), flags)
}
