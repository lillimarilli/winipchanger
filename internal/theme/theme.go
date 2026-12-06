package theme

import (
	"fmt"

	"golang.org/x/sys/windows/registry"
)

// RGB holds 8-bit red, green, blue channels.
type RGB struct {
	R, G, B uint8
}

// ColorRef returns Win32 COLORREF (0x00BBGGRR).
func (c RGB) ColorRef() uint32 {
	return uint32(c.R) | (uint32(c.G) << 8) | (uint32(c.B) << 16)
}

// Hex returns CSS "#RRGGBB".
func (c RGB) Hex() string {
	return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}

// Blend mixes c with other by factor t (0.0 .. 1.0).
func (c RGB) Blend(other RGB, t float64) RGB {
	clamp := func(v float64) uint8 {
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return uint8(v + 0.5)
	}
	return RGB{
		R: clamp(float64(c.R)*(1-t) + float64(other.R)*t),
		G: clamp(float64(c.G)*(1-t) + float64(other.G)*t),
		B: clamp(float64(c.B)*(1-t) + float64(other.B)*t),
	}
}

// Palette defines all UI colors for both native Win32 Flyouts and the Admin UI.
type Palette struct {
	IsDark        bool   `json:"isDark"`
	Mode          string `json:"mode"`
	Bg            RGB    `json:"-"`
	BgElevated    RGB    `json:"-"`
	BgHover       RGB    `json:"-"`
	BgActive      RGB    `json:"-"`
	Border        RGB    `json:"-"`
	Divider       RGB    `json:"-"`
	TextPrimary   RGB    `json:"-"`
	TextSecondary RGB    `json:"-"`
	TextMuted     RGB    `json:"-"`
	Accent        RGB    `json:"-"`
	AccentLight   RGB    `json:"-"`
	Success       RGB    `json:"-"`
	Warning       RGB    `json:"-"`
	Danger        RGB    `json:"-"`

	// Exported hex strings for JSON serialization into Admin UI
	BgHex            string `json:"bg"`
	BgElevatedHex    string `json:"bgElevated"`
	BgHoverHex       string `json:"bgHover"`
	BgActiveHex      string `json:"bgActive"`
	BorderHex        string `json:"border"`
	DividerHex       string `json:"divider"`
	TextPrimaryHex   string `json:"textPrimary"`
	TextSecondaryHex string `json:"textSecondary"`
	TextMutedHex     string `json:"textMuted"`
	AccentHex        string `json:"accent"`
	AccentLightHex   string `json:"accentLight"`
	SuccessHex       string `json:"success"`
	WarningHex       string `json:"warning"`
	DangerHex        string `json:"danger"`
}

func (p *Palette) populateHex() {
	p.BgHex = p.Bg.Hex()
	p.BgElevatedHex = p.BgElevated.Hex()
	p.BgHoverHex = p.BgHover.Hex()
	p.BgActiveHex = p.BgActive.Hex()
	p.BorderHex = p.Border.Hex()
	p.DividerHex = p.Divider.Hex()
	p.TextPrimaryHex = p.TextPrimary.Hex()
	p.TextSecondaryHex = p.TextSecondary.Hex()
	p.TextMutedHex = p.TextMuted.Hex()
	p.AccentHex = p.Accent.Hex()
	p.AccentLightHex = p.AccentLight.Hex()
	p.SuccessHex = p.Success.Hex()
	p.WarningHex = p.Warning.Hex()
	p.DangerHex = p.Danger.Hex()
}

// Resolve computes the active flat UI palette according to mode ("taskbar" or "dark") and Windows settings.
func Resolve(mode string) Palette {
	accent, accentLight, accentTaskbar := readWindowsAccent()
	systemLight, taskbarColored := readPersonalizeFlags()

	// Flat Dark Gray base (also used when Windows Taskbar is dark without accent tint)
	p := Palette{
		IsDark:        true,
		Mode:          mode,
		Bg:            RGB{32, 32, 32},    // #202020 Windows 11 dark taskbar tone
		BgElevated:    RGB{42, 42, 42},    // #2A2A2A flat surface card
		BgHover:       RGB{52, 52, 52},    // #343434 hover row
		BgActive:      RGB{45, 58, 70},    // tinted active row
		Border:        RGB{62, 62, 62},    // #3E3E3E crisp 1px border
		Divider:       RGB{48, 48, 48},    // #303030 divider
		TextPrimary:   RGB{245, 245, 245}, // #F5F5F5
		TextSecondary: RGB{180, 180, 180}, // #B4B4B4
		TextMuted:     RGB{130, 130, 130}, // #828282
		Accent:        accent,
		AccentLight:   accentLight,
		Success:       RGB{52, 211, 153}, // #34D399 emerald
		Warning:       RGB{251, 191, 36}, // #FBBF24 amber
		Danger:        RGB{248, 113, 113}, // #F87171 red
	}
	p.BgActive = p.Bg.Blend(accent, 0.22)

	if mode == "taskbar" {
		if taskbarColored {
			// Match accented Windows taskbar color (deep dark accent shade from AccentPalette)
			base := accentTaskbar.Blend(RGB{24, 24, 24}, 0.35)
			p.Bg = base
			p.BgElevated = base.Blend(RGB{255, 255, 255}, 0.06)
			p.BgHover = base.Blend(RGB{255, 255, 255}, 0.12)
			p.BgActive = base.Blend(accentLight, 0.22)
			p.Border = base.Blend(RGB{255, 255, 255}, 0.16)
			p.Divider = base.Blend(RGB{255, 255, 255}, 0.09)
		} else if systemLight {
			// Windows light taskbar surface (#F3F3F3)
			p.IsDark = false
			p.Bg = RGB{243, 243, 243}
			p.BgElevated = RGB{255, 255, 255}
			p.BgHover = RGB{229, 229, 229}
			p.BgActive = RGB{243, 243, 243}.Blend(accent, 0.15)
			p.Border = RGB{212, 212, 212}
			p.Divider = RGB{226, 226, 226}
			p.TextPrimary = RGB{26, 26, 26}
			p.TextSecondary = RGB{92, 92, 92}
			p.TextMuted = RGB{135, 135, 135}
			p.Success = RGB{16, 155, 108}
			p.Warning = RGB{217, 119, 6}
			p.Danger = RGB{220, 38, 38}
		}
	}

	p.populateHex()
	return p
}

func readPersonalizeFlags() (systemLight bool, taskbarColored bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false, false
	}
	defer k.Close()

	if v, _, err := k.GetIntegerValue("SystemUsesLightTheme"); err == nil {
		systemLight = (v == 1)
	}
	if v, _, err := k.GetIntegerValue("ColorPrevalence"); err == nil {
		taskbarColored = (v == 1)
	}
	return systemLight, taskbarColored
}

func readWindowsAccent() (accent RGB, accentLight RGB, accentTaskbar RGB) {
	// Default modern Windows cyan/blue accent
	accent = RGB{0, 120, 212}
	accentLight = RGB{76, 194, 255}
	accentTaskbar = RGB{0, 62, 116}

	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\Explorer\Accent`, registry.QUERY_VALUE)
	if err != nil {
		return
	}
	defer k.Close()

	// AccentPalette contains 8x 4-byte RGBA entries from lightest [0] to darkest [7]
	if pal, _, err := k.GetBinaryValue("AccentPalette"); err == nil && len(pal) >= 28 {
		accentLight = RGB{pal[4], pal[5], pal[6]}     // entry 1 (light accent for dark UI)
		accent = RGB{pal[12], pal[13], pal[14]}       // entry 3 (standard Windows accent)
		accentTaskbar = RGB{pal[20], pal[21], pal[22]} // entry 5 (Windows taskbar dark accent)
		return
	}

	if v, _, err := k.GetIntegerValue("AccentColorMenu"); err == nil {
		accent = RGB{
			R: uint8(v & 0xFF),
			G: uint8((v >> 8) & 0xFF),
			B: uint8((v >> 16) & 0xFF),
		}
		accentLight = accent.Blend(RGB{255, 255, 255}, 0.30)
		accentTaskbar = accent.Blend(RGB{16, 16, 16}, 0.55)
	}
	return
}
