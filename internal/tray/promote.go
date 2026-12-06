package tray

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const notifyIconSettingsKey = `Control Panel\NotifyIconSettings`

// GetDPIScale returns the system DPI scale factor (e.g. 1.0, 1.25, 1.5, 2.0).
func GetDPIScale() float64 {
	return getSystemDPIScale()
}

func currentExeMatchSuffix() string {
	exe, err := os.Executable()
	if err != nil {
		return `\winipchanger.exe`
	}
	return `\` + strings.ToLower(filepath.Base(exe))
}

// IsTrayIconPromoted checks if Windows 11 has IsPromoted=1 set for WinIPChanger in NotifyIconSettings.
func IsTrayIconPromoted() bool {
	parent, err := registry.OpenKey(registry.CURRENT_USER, notifyIconSettingsKey, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return false
	}
	defer parent.Close()

	names, err := parent.ReadSubKeyNames(-1)
	if err != nil {
		return false
	}

	suffix := currentExeMatchSuffix()
	for _, sub := range names {
		k, err := registry.OpenKey(parent, sub, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		exePath, _, err := k.GetStringValue("ExecutablePath")
		if err == nil && strings.HasSuffix(strings.ToLower(exePath), suffix) {
			val, _, errVal := k.GetIntegerValue("IsPromoted")
			k.Close()
			if errVal == nil && val == 1 {
				return true
			}
			continue
		}
		k.Close()
	}
	return false
}

// EnsureTrayIconPromoted sets IsPromoted=1 in HKCU\Control Panel\NotifyIconSettings for WinIPChanger.
// If force is false, it promotes the icon whenever IsPromoted hasn't been explicitly set yet (or was unset).
// If force is true, it sets IsPromoted=1 unconditionally.
// Returns (isPromoted, changed).
func EnsureTrayIconPromoted(force bool) (bool, bool) {
	parent, err := registry.OpenKey(registry.CURRENT_USER, notifyIconSettingsKey, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return false, false
	}
	defer parent.Close()

	names, err := parent.ReadSubKeyNames(-1)
	if err != nil {
		return false, false
	}

	suffix := currentExeMatchSuffix()
	promoted := false
	changed := false

	for _, sub := range names {
		k, err := registry.OpenKey(parent, sub, registry.QUERY_VALUE|registry.SET_VALUE)
		if err != nil {
			continue
		}
		exePath, _, err := k.GetStringValue("ExecutablePath")
		if err == nil && strings.HasSuffix(strings.ToLower(exePath), suffix) {
			curVal, _, errVal := k.GetIntegerValue("IsPromoted")
			if errVal == nil && curVal == 1 {
				promoted = true
			} else if force || errVal != nil {
				if errSet := k.SetDWordValue("IsPromoted", 1); errSet == nil {
					promoted = true
					changed = true
				}
			}
		}
		k.Close()
	}
	return promoted, changed
}

// SetTrayIconPromoted explicitly sets IsPromoted to 1 or 0 for all WinIPChanger entries in NotifyIconSettings.
func SetTrayIconPromoted(promote bool) bool {
	parent, err := registry.OpenKey(registry.CURRENT_USER, notifyIconSettingsKey, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return false
	}
	defer parent.Close()

	names, err := parent.ReadSubKeyNames(-1)
	if err != nil {
		return false
	}

	var target uint32
	if promote {
		target = 1
	}
	suffix := currentExeMatchSuffix()
	updated := false

	for _, sub := range names {
		k, err := registry.OpenKey(parent, sub, registry.QUERY_VALUE|registry.SET_VALUE)
		if err != nil {
			continue
		}
		exePath, _, err := k.GetStringValue("ExecutablePath")
		if err == nil && strings.HasSuffix(strings.ToLower(exePath), suffix) {
			if errSet := k.SetDWordValue("IsPromoted", target); errSet == nil {
				updated = true
			}
		}
		k.Close()
	}
	return updated
}
