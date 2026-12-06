package winutil

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modUser32              = windows.NewLazySystemDLL("user32.dll")
	procOpenClipboard      = modUser32.NewProc("OpenClipboard")
	procCloseClipboard     = modUser32.NewProc("CloseClipboard")
	procEmptyClipboard     = modUser32.NewProc("EmptyClipboard")
	procSetClipboardData   = modUser32.NewProc("SetClipboardData")

	modKernel32            = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalAlloc        = modKernel32.NewProc("GlobalAlloc")
	procGlobalLock         = modKernel32.NewProc("GlobalLock")
	procGlobalUnlock       = modKernel32.NewProc("GlobalUnlock")

	modComdlg32            = windows.NewLazySystemDLL("comdlg32.dll")
	procGetOpenFileNameW   = modComdlg32.NewProc("GetOpenFileNameW")
	procGetSaveFileNameW   = modComdlg32.NewProc("GetSaveFileNameW")
)

const (
	cfUnicodeText     = 13
	gmemMoveable      = 0x0002
	ofnExplorer       = 0x00080000
	ofnFileMustExist  = 0x00001000
	ofnPathMustExist  = 0x00000800
	ofnOverwritePrompt = 0x00000002
	ofnNoChangeDir    = 0x00000008
)

// CopyToClipboard copies UTF-16 text into the Windows clipboard.
func CopyToClipboard(text string) bool {
	u16, err := windows.UTF16FromString(text)
	if err != nil {
		return false
	}
	r, _, _ := procOpenClipboard.Call(0)
	if r == 0 {
		return false
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()

	byteLen := uintptr(len(u16) * 2)
	hMem, _, _ := procGlobalAlloc.Call(gmemMoveable, byteLen)
	if hMem == 0 {
		return false
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		return false
	}
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), len(u16))
	copy(dst, u16)
	procGlobalUnlock.Call(hMem)

	res, _, _ := procSetClipboardData.Call(cfUnicodeText, hMem)
	return res != 0
}

type openFileNameW struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        uintptr
	dwReserved        uint32
	flagsEx           uint32
}

func makeFilter() []uint16 {
	// "JSON-Dateien (*.json)\0*.json\0Alle Dateien (*.*)\0*.*\0\0"
	s := "JSON-Profile (*.json)\x00*.json\x00Alle Dateien (*.*)\x00*.*\x00\x00"
	out := make([]uint16, 0, len(s))
	for _, r := range s {
		out = append(out, uint16(r))
	}
	return out
}

func OpenJSONFileDialog(owner uintptr) string {
	filter := makeFilter()
	fileBuf := make([]uint16, 1024)
	title, _ := windows.UTF16PtrFromString("Netzwerk-Profile importieren")
	defExt, _ := windows.UTF16PtrFromString("json")

	ofn := openFileNameW{
		hwndOwner:   owner,
		lpstrFilter: &filter[0],
		lpstrFile:   &fileBuf[0],
		nMaxFile:    uint32(len(fileBuf)),
		lpstrTitle:  title,
		flags:       ofnExplorer | ofnFileMustExist | ofnPathMustExist | ofnNoChangeDir,
		lpstrDefExt: defExt,
	}
	ofn.lStructSize = uint32(unsafe.Sizeof(ofn))

	r, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if r == 0 {
		return ""
	}
	return windows.UTF16ToString(fileBuf)
}

func SaveJSONFileDialog(owner uintptr, defaultName string) string {
	filter := makeFilter()
	fileBuf := make([]uint16, 1024)
	if defaultName != "" {
		u16, _ := windows.UTF16FromString(defaultName)
		copy(fileBuf, u16)
	}
	title, _ := windows.UTF16PtrFromString("Netzwerk-Profile exportieren")
	defExt, _ := windows.UTF16PtrFromString("json")

	ofn := openFileNameW{
		hwndOwner:   owner,
		lpstrFilter: &filter[0],
		lpstrFile:   &fileBuf[0],
		nMaxFile:    uint32(len(fileBuf)),
		lpstrTitle:  title,
		flags:       ofnExplorer | ofnPathMustExist | ofnOverwritePrompt | ofnNoChangeDir,
		lpstrDefExt: defExt,
	}
	ofn.lStructSize = uint32(unsafe.Sizeof(ofn))

	r, _, _ := procGetSaveFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if r == 0 {
		return ""
	}
	return windows.UTF16ToString(fileBuf)
}
