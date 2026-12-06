package tray

import (
	"fmt"
	"strings"
	"sync"
	"time"
	"unsafe"

	"winipchanger/internal/config"
	"winipchanger/internal/network"
	"winipchanger/internal/theme"
	"winipchanger/internal/winutil"

	"golang.org/x/sys/windows"
)

var (
	modShell32             = windows.NewLazySystemDLL("shell32.dll")
	procShellNotifyIconW   = modShell32.NewProc("Shell_NotifyIconW")

	procGetCursorPos       = modUser32.NewProc("GetCursorPos")
	procGetMessageW        = modUser32.NewProc("GetMessageW")
	procTranslateMessage   = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW   = modUser32.NewProc("DispatchMessageW")
	procPostMessageW       = modUser32.NewProc("PostMessageW")
	procPostQuitMessage    = modUser32.NewProc("PostQuitMessage")
	procDestroyWindow      = modUser32.NewProc("DestroyWindow")
	procRegisterWindowMsgW = modUser32.NewProc("RegisterWindowMessageW")
	procSetTimer           = modUser32.NewProc("SetTimer")
	procSystemParametersInfoW = modUser32.NewProc("SystemParametersInfoW")
)

const (
	wmTrayCallback      = 0x8000 + 42 // WM_APP + 42
	wmRefreshTray       = 0x8000 + 43
	wmQuitTray          = 0x8000 + 44
	wmOpenAdminExternal = 0x8000 + 45
	wmReAddTray         = 0x8000 + 46
	wmTimer             = 0x0113

	wmRButtonUp    = 0x0205
	wmContextMenu  = 0x007B

	nimAdd         = 0x00000000
	nimModify      = 0x00000001
	nimDelete      = 0x00000002

	nifMessage     = 0x00000001
	nifIcon        = 0x00000002
	nifTip         = 0x00000004
	nifInfo        = 0x00000010

	niifInfo       = 0x00000001
	niifWarning    = 0x00000002
	niifError      = 0x00000003
	niifNoSound    = 0x00000010
)

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         windows.GUID
	hBalloonIcon     uintptr
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      winPoint
}

// AdminNavigationAction tells the Admin UI window which view/action to open.
type AdminNavigationAction struct {
	View        string // "list", "new", "edit", "snapshot"
	ProfileID   string
	AdapterName string
}

// Controller manages the System Tray icon, custom Left/Right-click flyouts, and actions.
type Controller struct {
	store          *config.Store
	onOpenAdmin    func(action AdminNavigationAction)
	onQuit         func()

	hwnd           uintptr
	flyout         *FlyoutWindow
	wmTaskbarReset uint32

	icons          map[IconState]uintptr
	curIconState   IconState

	mu             sync.Mutex
	lastStatusMsg  string
	lastStatusOk   bool
	switching      bool
}

var globalController *Controller

func NewController(store *config.Store, onOpenAdmin func(AdminNavigationAction), onQuit func()) *Controller {
	return &Controller{
		store:        store,
		onOpenAdmin:  onOpenAdmin,
		onQuit:       onQuit,
		icons:        make(map[IconState]uintptr),
		curIconState: IconStateDHCP,
		lastStatusOk: true,
	}
}

func (c *Controller) SetStatus(msg string, ok bool) {
	c.mu.Lock()
	c.lastStatusMsg = msg
	c.lastStatusOk = ok
	c.mu.Unlock()
	c.PostRefresh()
}

func (c *Controller) PostRefresh() {
	if c.hwnd != 0 {
		procPostMessageW.Call(c.hwnd, wmRefreshTray, 0, 0)
	}
}

func (c *Controller) PostReAdd() {
	if c.hwnd != 0 {
		procPostMessageW.Call(c.hwnd, wmReAddTray, 0, 0)
	}
}

func (c *Controller) PostQuit() {
	if c.hwnd != 0 {
		procPostMessageW.Call(c.hwnd, wmQuitTray, 0, 0)
	}
}

func (c *Controller) FlyoutHWND() uintptr {
	if c.flyout != nil {
		return c.flyout.hwnd
	}
	return 0
}

func (c *Controller) OpenQuickSwitchPreview() {
	c.showQuickSwitchFlyout()
}

func (c *Controller) OpenAdminMenuPreview() {
	c.showAdminFlyout()
}

// WakeExistingInstance tells an already-running Tray instance to open the Admin UI.
func WakeExistingInstance() {
	procFindWindowW := modUser32.NewProc("FindWindowW")
	cls, _ := windows.UTF16PtrFromString("WinIPChangerTrayHost")
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(cls)), 0)
	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmOpenAdminExternal, 0, 0)
	}
}

func (c *Controller) Run() error {
	globalController = c

	var hInstance windows.Handle
	_ = windows.GetModuleHandleEx(0, nil, &hInstance)

	// Pre-render sharp DPI-appropriate tray icons for each state
	iconPx := int(32 * getSystemDPIScale())
	if iconPx < 32 {
		iconPx = 32
	}
	c.icons[IconStateDHCP] = CreateHICON(RenderIconImage(iconPx, IconStateDHCP))
	c.icons[IconStateStaticActive] = CreateHICON(RenderIconImage(iconPx, IconStateStaticActive))
	c.icons[IconStateOffline] = CreateHICON(RenderIconImage(iconPx, IconStateOffline))
	defer func() {
		for _, ic := range c.icons {
			DestroyHICON(ic)
		}
	}()

	tbStr, _ := windows.UTF16PtrFromString("TaskbarCreated")
	rMsg, _, _ := procRegisterWindowMsgW.Call(uintptr(unsafe.Pointer(tbStr)))
	c.wmTaskbarReset = uint32(rMsg)

	className, _ := windows.UTF16PtrFromString("WinIPChangerTrayHost")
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
		lpfnWndProc:   windows.NewCallback(trayWndProc),
		hInstance:     hInstance,
		hIcon:         c.icons[IconStateDHCP],
		hIconSm:       c.icons[IconStateDHCP],
		lpszClassName: className,
	}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		0,
		0,
		0, 0, 0, 0,
		0, 0,
		uintptr(hInstance),
		0,
	)
	if hwnd == 0 {
		return fmt.Errorf("konnte Tray-Hostfenster nicht erstellen")
	}
	c.hwnd = hwnd
	c.flyout = newFlyoutWindow(hInstance)

	c.addTrayIcon()
	if _, changed := EnsureTrayIconPromoted(false); changed {
		c.removeTrayIcon()
		c.addTrayIcon()
	}
	c.refreshTrayIconAndTip()

	// Follow-up check after 400ms in case Explorer created NotifyIconSettings entry asynchronously
	go func() {
		time.Sleep(400 * time.Millisecond)
		if _, changed := EnsureTrayIconPromoted(false); changed && c.hwnd != 0 {
			procPostMessageW.Call(c.hwnd, wmReAddTray, 0, 0)
		}
	}()

	// Refresh live network status every 6 seconds in tray tooltip/icon
	procSetTimer.Call(c.hwnd, 1, 6000, 0)

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

	c.removeTrayIcon()
	return nil
}

func (c *Controller) addTrayIcon() {
	nid := notifyIconDataW{
		hWnd:             c.hwnd,
		uID:              1,
		uFlags:           nifMessage | nifIcon | nifTip,
		uCallbackMessage: wmTrayCallback,
		hIcon:            c.icons[c.curIconState],
	}
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	copyUTF16Fixed(nid.szTip[:], "WinIPChanger – Links: Schnellwechsel | Rechts: Admin")
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
}

func (c *Controller) removeTrayIcon() {
	nid := notifyIconDataW{
		hWnd: c.hwnd,
		uID:  1,
	}
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func (c *Controller) ShowBalloon(title, message string, isError bool) {
	nid := notifyIconDataW{
		hWnd:        c.hwnd,
		uID:         1,
		uFlags:      nifInfo,
		dwInfoFlags: niifInfo | niifNoSound,
	}
	if isError {
		nid.dwInfoFlags = niifError
	}
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	copyUTF16Fixed(nid.szInfoTitle[:], title)
	copyUTF16Fixed(nid.szInfo[:], message)
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (c *Controller) refreshTrayIconAndTip() {
	adapters, _ := network.ListAdapters()
	cfg := c.store.Get()

	anyConnected := false
	var primaryLine string
	for _, a := range adapters {
		if a.IsVirtual {
			continue
		}
		if a.Connected {
			anyConnected = true
			mode := "Statisch"
			if a.DHCPEnabled {
				mode = "DHCP"
			}
			ip := a.PrimaryIP
			if ip == "" {
				ip = "keine IP"
			}
			if primaryLine == "" {
				primaryLine = fmt.Sprintf("%s: %s (%s)", a.Name, ip, mode)
			}
		}
	}

	var activeProfName string
	for _, p := range cfg.Profiles {
		if network.IsProfileActive(adapters, p) {
			activeProfName = p.Name
			break
		}
	}

	state := IconStateOffline
	if anyConnected {
		if activeProfName != "" {
			state = IconStateStaticActive
		} else {
			state = IconStateDHCP
		}
	}
	c.curIconState = state

	var tip string
	if activeProfName != "" && primaryLine != "" {
		tip = fmt.Sprintf("WinIPChanger • %s\n%s", activeProfName, primaryLine)
	} else if primaryLine != "" {
		tip = fmt.Sprintf("WinIPChanger\n%s", primaryLine)
	} else {
		tip = "WinIPChanger – Kein Netzwerkkabel verbunden"
	}

	nid := notifyIconDataW{
		hWnd:   c.hwnd,
		uID:    1,
		uFlags: nifIcon | nifTip,
		hIcon:  c.icons[state],
	}
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	copyUTF16Fixed(nid.szTip[:], tip)
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func trayWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	c := globalController
	if c == nil {
		r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
		return r
	}

	if c.wmTaskbarReset != 0 && uint32(msg) == c.wmTaskbarReset {
		c.addTrayIcon()
		c.refreshTrayIconAndTip()
		return 0
	}

	switch msg {
	case wmTrayCallback:
		ev := uint32(lParam & 0xFFFF)
		switch ev {
		case wmLButtonUp:
			c.showQuickSwitchFlyout()
		case wmRButtonUp, wmContextMenu:
			c.showAdminFlyout()
		}
		return 0

	case wmRefreshTray:
		c.refreshTrayIconAndTip()
		return 0

	case wmTimer:
		c.refreshTrayIconAndTip()
		return 0

	case wmReAddTray:
		c.removeTrayIcon()
		c.addTrayIcon()
		c.refreshTrayIconAndTip()
		return 0

	case wmOpenAdminExternal:
		if c.onOpenAdmin != nil {
			c.onOpenAdmin(AdminNavigationAction{View: "list"})
		}
		return 0

	case wmQuitTray:
		if c.flyout != nil {
			c.flyout.Hide()
		}
		procDestroyWindow.Call(hwnd)
		procPostQuitMessage.Call(0)
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func getCursorPoint() (int32, int32) {
	var pt winPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	return pt.X, pt.Y
}

// showQuickSwitchFlyout renders the Left-Click quick profile switcher above the clock.
func (c *Controller) showQuickSwitchFlyout() {
	cfg := c.store.Get()
	pal := theme.Resolve(cfg.ThemeMode)
	adapters, _ := network.ListAdapters()
	elevated := network.IsElevated()

	var items []FlyoutItem

	// 1. Header
	adminBadge := "ADMIN"
	badgeCol := pal.Success
	if !elevated {
		adminBadge = "UAC-Modus"
		badgeCol = pal.Warning
	}
	items = append(items, FlyoutItem{
		Kind:       ItemHeader,
		Title:      "Netzwerk Schnellwechsel",
		RightBadge: adminBadge,
		BadgeColor: badgeCol,
	})

	// 2. Live Adapter Status rows (click copies IP to clipboard!)
	items = append(items, FlyoutItem{
		Kind:  ItemSection,
		Title: "Aktueller Netzwerk-Status (Klick kopiert IP)",
	})

	referencedAdapters := make(map[string]bool)
	for _, p := range cfg.Profiles {
		referencedAdapters[strings.ToLower(p.AdapterName)] = true
	}

	shownAdapters := 0
	for _, a := range adapters {
		if a.IsVirtual && !referencedAdapters[strings.ToLower(a.Name)] {
			continue
		}
		shownAdapters++
		adapterCopy := a
		dotCol := pal.TextMuted
		stateWord := "Getrennt"
		if a.Connected {
			dotCol = pal.Success
			stateWord = "Verbunden"
		}
		modeBadge := "Statisch"
		modeCol := pal.AccentLight
		if a.DHCPEnabled {
			modeBadge = "DHCP"
			modeCol = pal.TextSecondary
		}

		ipLabel := a.PrimaryIP
		if ipLabel == "" {
			ipLabel = "Keine IPv4"
		} else {
			pref := config.MaskToPrefixLength(a.PrimaryMask)
			if pref > 0 {
				ipLabel = fmt.Sprintf("%s /%d", ipLabel, pref)
			}
		}
		if len(a.IPs) > 1 {
			ipLabel += fmt.Sprintf(" (+%d Alias)", len(a.IPs)-1)
		}
		gwPart := ""
		if a.Gateway != "" {
			gwPart = "  •  GW " + a.Gateway
		}

		items = append(items, FlyoutItem{
			Kind:       ItemAdapterStatus,
			Title:      fmt.Sprintf("%s  (%s)", a.Name, stateWord),
			Subtitle:   ipLabel + gwPart,
			RightBadge: modeBadge,
			BadgeColor: modeCol,
			HasDot:     true,
			DotColor:   dotCol,
			Clickable:  a.PrimaryIP != "",
			OnClick: func() {
				if adapterCopy.PrimaryIP != "" && winutil.CopyToClipboard(adapterCopy.PrimaryIP) {
					c.SetStatus(fmt.Sprintf("IP %s in Zwischenablage kopiert", adapterCopy.PrimaryIP), true)
				}
			},
		})
	}

	items = append(items, FlyoutItem{Kind: ItemSeparator})

	// 3. Saved Profiles
	items = append(items, FlyoutItem{
		Kind:  ItemSection,
		Title: "Gespeicherte Profile",
	})

	if len(cfg.Profiles) == 0 {
		items = append(items, FlyoutItem{
			Kind:      ItemAction,
			Title:     "+  Erstes Netzwerk-Profil jetzt anlegen...",
			Subtitle:  "Öffnet den Profil-Editor mit vorausgefüllter Subnetzmaske",
			HasDot:    true,
			DotColor:  pal.AccentLight,
			Clickable: true,
			OnClick: func() {
				if c.onOpenAdmin != nil {
					c.onOpenAdmin(AdminNavigationAction{View: "new"})
				}
			},
		})
	} else {
		for _, p := range cfg.Profiles {
			prof := p
			active := network.IsProfileActive(adapters, prof)
			pColor := ParseHexColor(prof.Color, pal.AccentLight)

			var sub string
			var badge string
			var bCol theme.RGB

			if prof.Mode == "dhcp" {
				sub = fmt.Sprintf("%s  •  Automatisch beziehen (DHCP)", prof.AdapterName)
			} else {
				pref := config.MaskToPrefixLength(prof.SubnetMask)
				sub = fmt.Sprintf("%s  •  %s /%d", prof.AdapterName, prof.IPAddress, pref)
				if prof.Gateway != "" {
					sub += fmt.Sprintf("  •  GW %s", prof.Gateway)
				}
			}

			if active {
				badge = "✓ Aktiv"
				bCol = pal.Success
			} else if prof.Mode == "alias" {
				badge = "+Zweit-IP"
				bCol = pal.AccentLight
			}

			items = append(items, FlyoutItem{
				Kind:       ItemProfileSwitch,
				Title:      prof.Name,
				Subtitle:   sub,
				RightBadge: badge,
				BadgeColor: bCol,
				HasDot:     true,
				DotColor:   pColor,
				Active:     active,
				Clickable:  true,
				OnClick: func() {
					c.triggerProfileSwitch(prof)
				},
			})
		}
	}

	// 4. Quick 1-Click DHCP fallback per physical adapter
	items = append(items, FlyoutItem{Kind: ItemSeparator})
	items = append(items, FlyoutItem{
		Kind:  ItemSection,
		Title: "Schnell zurück auf DHCP",
	})
	for _, a := range adapters {
		if a.IsVirtual && !referencedAdapters[strings.ToLower(a.Name)] {
			continue
		}
		adapterName := a.Name
		isDHCP := a.DHCPEnabled
		badge := ""
		if isDHCP {
			badge = "✓ DHCP"
		}
		items = append(items, FlyoutItem{
			Kind:       ItemAction,
			Title:      fmt.Sprintf("↻  %s auf Automatisch (DHCP)", adapterName),
			RightBadge: badge,
			BadgeColor: pal.Success,
			Clickable:  true,
			OnClick: func() {
				c.triggerDHCPSwitch(adapterName)
			},
		})
	}

	// 5. Recent status feedback footer
	c.mu.Lock()
	statusMsg := c.lastStatusMsg
	statusOk := c.lastStatusOk
	c.mu.Unlock()
	if statusMsg != "" {
		items = append(items, FlyoutItem{Kind: ItemSeparator})
		dotCol := pal.Success
		if !statusOk {
			dotCol = pal.Danger
		}
		items = append(items, FlyoutItem{
			Kind:     ItemStatusBanner,
			Title:    statusMsg,
			HasDot:   true,
			DotColor: dotCol,
		})
	}

	cx, cy := getCursorPoint()
	c.flyout.ShowAt(cx, cy, 388, pal, items)
}

// showAdminFlyout renders the compact Right-Click Admin & Profile management menu above the clock.
func (c *Controller) showAdminFlyout() {
	cfg := c.store.Get()
	pal := theme.Resolve(cfg.ThemeMode)
	adapters, _ := network.ListAdapters()

	var items []FlyoutItem

	items = append(items, FlyoutItem{
		Kind:       ItemHeader,
		Title:      "Admin-Menü",
		RightBadge: fmt.Sprintf("%d Profile", len(cfg.Profiles)),
		BadgeColor: pal.AccentLight,
	})

	items = append(items, FlyoutItem{
		Kind:      ItemAction,
		Title:     "+  Neues Profil anlegen...",
		Clickable: true,
		OnClick: func() {
			if c.onOpenAdmin != nil {
				c.onOpenAdmin(AdminNavigationAction{View: "new"})
			}
		},
	})

	defaultAdapter := ""
	for _, a := range adapters {
		if !a.IsVirtual && a.Connected {
			defaultAdapter = a.Name
			break
		}
	}
	if defaultAdapter == "" && len(adapters) > 0 {
		defaultAdapter = adapters[0].Name
	}

	items = append(items, FlyoutItem{
		Kind:      ItemAction,
		Title:     "◎  Aktuelle IP als Profil speichern...",
		Clickable: true,
		OnClick: func() {
			if c.onOpenAdmin != nil {
				c.onOpenAdmin(AdminNavigationAction{View: "snapshot", AdapterName: defaultAdapter})
			}
		},
	})

	items = append(items, FlyoutItem{
		Kind:      ItemAction,
		Title:     "⚙  Profile & Einstellungen...",
		Clickable: true,
		OnClick: func() {
			if c.onOpenAdmin != nil {
				c.onOpenAdmin(AdminNavigationAction{View: "list"})
			}
		},
	})

	if len(cfg.Profiles) > 0 {
		items = append(items, FlyoutItem{Kind: ItemSeparator})
		items = append(items, FlyoutItem{
			Kind:  ItemSection,
			Title: "Bearbeiten / Löschen",
		})
		limit := len(cfg.Profiles)
		if limit > 8 {
			limit = 8
		}
		for i := 0; i < limit; i++ {
			prof := cfg.Profiles[i]
			pCol := ParseHexColor(prof.Color, pal.AccentLight)
			sub := fmt.Sprintf("%s  •  %s", prof.AdapterName, prof.IPAddress)
			if prof.Mode == "dhcp" {
				sub = fmt.Sprintf("%s  •  DHCP", prof.AdapterName)
			}
			items = append(items, FlyoutItem{
				Kind:         ItemProfileAdmin,
				Title:        prof.Name,
				Subtitle:     sub,
				HasDot:       true,
				DotColor:     pCol,
				DangerAction: "Löschen",
				Clickable:    true,
				OnClick: func() {
					if c.onOpenAdmin != nil {
						c.onOpenAdmin(AdminNavigationAction{View: "edit", ProfileID: prof.ID})
					}
				},
				OnDangerClick: func() {
					if ConfirmBox(c.hwnd, "Profil löschen", fmt.Sprintf("Möchtest du das Profil „%s“ wirklich löschen?", prof.Name)) {
						_ = c.store.DeleteProfile(prof.ID)
						c.SetStatus(fmt.Sprintf("Profil „%s“ gelöscht", prof.Name), true)
					}
				},
			})
		}
	}

	items = append(items, FlyoutItem{Kind: ItemSeparator})

	items = append(items, FlyoutItem{
		Kind:      ItemAction,
		Title:     "✕  Beenden",
		HasDot:    true,
		DotColor:  pal.Danger,
		Clickable: true,
		OnClick: func() {
			if c.onQuit != nil {
				c.onQuit()
			}
			c.PostQuit()
		},
	})

	cx, cy := getCursorPoint()
	c.flyout.ShowAt(cx, cy, 326, pal, items)
}

func (c *Controller) triggerProfileSwitch(p config.Profile) {
	c.mu.Lock()
	if c.switching {
		c.mu.Unlock()
		return
	}
	c.switching = true
	c.lastStatusMsg = fmt.Sprintf("Schalte um auf „%s“...", p.Name)
	c.lastStatusOk = true
	c.mu.Unlock()

	go func() {
		defer func() {
			c.mu.Lock()
			c.switching = false
			c.mu.Unlock()
		}()

		cfg := c.store.Get()
		res := network.ApplyProfile(p, cfg.FlushDNSOnSwitch, cfg.PingCheckOnSwitch)
		c.SetStatus(res.Message, res.Success)
		if res.Success {
			c.ShowBalloon("Netzwerk-Profil aktiv", res.Message, false)
		} else {
			c.ShowBalloon("Fehler beim Profilwechsel", res.Message, true)
		}
	}()
}

func (c *Controller) triggerDHCPSwitch(adapterName string) {
	c.mu.Lock()
	if c.switching {
		c.mu.Unlock()
		return
	}
	c.switching = true
	c.lastStatusMsg = fmt.Sprintf("Stelle %s auf DHCP um...", adapterName)
	c.lastStatusOk = true
	c.mu.Unlock()

	go func() {
		defer func() {
			c.mu.Lock()
			c.switching = false
			c.mu.Unlock()
		}()

		cfg := c.store.Get()
		res := network.ApplyDHCP(adapterName, cfg.FlushDNSOnSwitch)
		c.SetStatus(res.Message, res.Success)
		if res.Success {
			c.ShowBalloon("DHCP aktiviert", res.Message, false)
		} else {
			c.ShowBalloon("DHCP-Fehler", res.Message, true)
		}
	}()
}

func copyUTF16Fixed(dst []uint16, s string) {
	for i := range dst {
		dst[i] = 0
	}
	u16, _ := windows.UTF16FromString(s)
	n := len(u16)
	if n > len(dst)-1 {
		n = len(dst) - 1
	}
	copy(dst[:n], u16[:n])
	dst[n] = 0
}
