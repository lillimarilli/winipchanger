package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"time"

	"winipchanger/internal/adminui"
	"winipchanger/internal/autostart"
	"winipchanger/internal/config"
	"winipchanger/internal/network"
	"winipchanger/internal/theme"
	"winipchanger/internal/tray"

	"golang.org/x/sys/windows"
)

var (
	modUser32                          = windows.NewLazySystemDLL("user32.dll")
	procSetProcessDpiAwarenessContext  = modUser32.NewProc("SetProcessDpiAwarenessContext")
)

func enablePerMonitorDPI() {
	if err := procSetProcessDpiAwarenessContext.Find(); err == nil {
		// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4
		ctx := ^uintptr(3)
		procSetProcessDpiAwarenessContext.Call(ctx)
	}
}

func main() {
	enablePerMonitorDPI()

	// Handle short-lived privileged/utility CLI flags before creating single-instance mutex
	if handled, exitCode := handleCLI(os.Args[1:]); handled {
		os.Exit(exitCode)
	}

	// Ensure only one Tray instance runs per user session
	mutexName, _ := windows.UTF16PtrFromString("Local\\WinIPChanger_SingleInstance_v1")
	hMutex, err := windows.CreateMutex(nil, false, mutexName)
	if err == windows.ERROR_ALREADY_EXISTS {
		if hMutex != 0 {
			_ = windows.CloseHandle(hMutex)
		}
		tray.WakeExistingInstance()
		return
	}
	if hMutex != 0 {
		defer windows.CloseHandle(hMutex)
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	store, _ := config.NewStore()

	var adminMgr *adminui.Manager
	var trayCtrl *tray.Controller

	trayCtrl = tray.NewController(
		store,
		func(nav tray.AdminNavigationAction) {
			if adminMgr != nil {
				adminMgr.Open(nav)
			}
		},
		func() {
			if adminMgr != nil {
				adminMgr.Shutdown()
			}
		},
	)
	adminMgr = adminui.NewManager(store, trayCtrl)
	go func() {
		time.Sleep(250 * time.Millisecond)
		adminMgr.Warmup()
	}()

	// On first interactive launch with 0 profiles, show a gentle tray hint
	isLogonAutostart := false
	for _, a := range os.Args[1:] {
		if a == "--tray" {
			isLogonAutostart = true
			break
		}
	}
	if !isLogonAutostart && len(store.Get().Profiles) == 0 {
		go func() {
			time.Sleep(700 * time.Millisecond)
			trayCtrl.ShowBalloon(
				"WinIPChanger bereit",
				"Links-Klick: Schneller Profilwechsel | Rechts-Klick: Admin-Menü & Profile anlegen.",
				false,
			)
		}()
	}

	_ = trayCtrl.Run()
}

func handleCLI(args []string) (bool, int) {
	if len(args) == 0 {
		return false, 0
	}
	switch args[0] {
	case "--gen-icon":
		if len(args) < 2 {
			return true, 1
		}
		if err := tray.WriteICOFile(args[1]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return true, 1
		}
		return true, 0

	case "--apply-profile":
		if len(args) < 2 {
			return true, 1
		}
		store, err := config.NewStore()
		if err != nil {
			return true, 1
		}
		prof, ok := store.GetProfile(args[1])
		if !ok {
			return true, 2
		}
		if err := network.ApplyProfileDirect(prof); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return true, 3
		}
		return true, 0

	case "--apply-dhcp":
		if len(args) < 2 {
			return true, 1
		}
		if err := network.ApplyDHCPElevated(args[1]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return true, 3
		}
		return true, 0

	case "--enable-autostart":
		if err := autostart.SetEnabledDirect(true); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return true, 1
		}
		return true, 0

	case "--disable-autostart":
		if err := autostart.SetEnabledDirect(false); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return true, 1
		}
		return true, 0

	case "--status-json":
		adapters, err := network.ListAdapters()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return true, 1
		}
		out := map[string]any{
			"elevated":  network.IsElevated(),
			"autostart": autostart.IsEnabled(),
			"palette":   theme.Resolve("taskbar"),
			"adapters":  adapters,
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)
		return true, 0
	}
	return false, 0
}
