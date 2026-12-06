package adminui

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"sync"
	"time"
	"unsafe"

	"winipchanger/internal/autostart"
	"winipchanger/internal/config"
	"winipchanger/internal/network"
	"winipchanger/internal/theme"
	"winipchanger/internal/tray"
	"winipchanger/internal/winutil"

	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

//go:embed ui.html
var embeddedHTML string

var (
	modUser32               = windows.NewLazySystemDLL("user32.dll")
	procRegisterClassExW    = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW     = modUser32.NewProc("CreateWindowExW")
	procDefWindowProcW      = modUser32.NewProc("DefWindowProcW")
	procShowWindow          = modUser32.NewProc("ShowWindow")
	procSetForegroundWindow = modUser32.NewProc("SetForegroundWindow")
	procSetFocus            = modUser32.NewProc("SetFocus")
	procSendMessageW        = modUser32.NewProc("SendMessageW")
	procPostMessageW        = modUser32.NewProc("PostMessageW")
	procPostThreadMessageW  = modUser32.NewProc("PostThreadMessageW")
	procPostQuitMessage     = modUser32.NewProc("PostQuitMessage")
	procDestroyWindow       = modUser32.NewProc("DestroyWindow")
	procGetMessageW         = modUser32.NewProc("GetMessageW")
	procTranslateMessage    = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW    = modUser32.NewProc("DispatchMessageW")
	procGetAncestor         = modUser32.NewProc("GetAncestor")
	procIsDialogMessageW    = modUser32.NewProc("IsDialogMessageW")
	procGetSystemMetrics    = modUser32.NewProc("GetSystemMetrics")
	procAdjustWindowRect    = modUser32.NewProc("AdjustWindowRect")
	procLoadCursorW              = modUser32.NewProc("LoadCursorW")
	procIsIconic                 = modUser32.NewProc("IsIconic")
	procIsWindowVisible          = modUser32.NewProc("IsWindowVisible")
	procGetWindowLongPtrW        = modUser32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW        = modUser32.NewProc("SetWindowLongPtrW")
	procSetLayeredWindowAttrs    = modUser32.NewProc("SetLayeredWindowAttributes")

	modGdi32             = windows.NewLazySystemDLL("gdi32.dll")
	procCreateSolidBrush = modGdi32.NewProc("CreateSolidBrush")

	modKernel32            = windows.NewLazySystemDLL("kernel32.dll")
	procGetCurrentThreadId = modKernel32.NewProc("GetCurrentThreadId")

	modDwmapi                 = windows.NewLazySystemDLL("dwmapi.dll")
	procDwmSetWindowAttribute = modDwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	// Fixed-size window style WITHOUT WS_VISIBLE and WITHOUT WS_THICKFRAME/WS_MAXIMIZEBOX
	wsFixedWindow = 0x00000000 | 0x00C00000 | 0x00080000 | 0x00020000 // WS_OVERLAPPED | WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX

	wmMove      = 0x0003
	wmSize      = 0x0005
	wmActivate  = 0x0006
	wmClose     = 0x0010
	wmDestroy   = 0x0002
	wmQuit      = 0x0012
	wmSetIcon   = 0x0080
	wmMoving    = 0x0216
	wmApp       = 0x8000
	waInactive  = 0
	gaRoot      = 2

	swHide      = 0
	swShow      = 5
	swRestore   = 9
	idcArrow    = 32512

	dwmwaUseImmersiveDarkMode = 20
)

type winPoint struct {
	X, Y int32
}

type winRect struct {
	Left, Top, Right, Bottom int32
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
}

type rpcMessage struct {
	ID     int               `json:"id"`
	Method string            `json:"method"`
	Params []json.RawMessage `json:"params"`
}

type UIStateResponse struct {
	Profiles          []config.Profile      `json:"profiles"`
	Adapters          []network.AdapterInfo `json:"adapters"`
	ActiveIDs         map[string]bool       `json:"activeIds"`
	Elevated          bool                  `json:"elevated"`
	Autostart         bool                  `json:"autostart"`
	TrayPinned        bool                  `json:"trayPinned"`
	ThemeMode         string                `json:"themeMode"`
	FlushDNSOnSwitch  bool                  `json:"flushDnsOnSwitch"`
	PingCheckOnSwitch bool                  `json:"pingCheckOnSwitch"`
	ConfigPath        string                `json:"configPath"`
	Palette           theme.Palette         `json:"palette"`
}

type Manager struct {
	store    *config.Store
	trayCtrl *tray.Controller

	mu           sync.Mutex
	started      bool
	quitting     bool
	wantVisible  bool
	domReady     bool
	hwnd         uintptr
	threadID     uintptr
	chromium     *edge.Chromium
	bindings     map[string]interface{}
	dispatchq    []func()
	pendingNav   tray.AdminNavigationAction
	domReadyOnce sync.Once
	domReadyCh   chan struct{}
}

var activeManager *Manager

func NewManager(store *config.Store, trayCtrl *tray.Controller) *Manager {
	m := &Manager{
		store:      store,
		trayCtrl:   trayCtrl,
		bindings:   make(map[string]interface{}),
		pendingNav: tray.AdminNavigationAction{View: "list"},
		domReadyCh: make(chan struct{}),
	}
	activeManager = m
	return m
}

// Warmup preloads WebView2 and renders the Admin UI invisibly in the background so the first open is instant and flash-free.
func (m *Manager) Warmup() {
	m.mu.Lock()
	if !m.started {
		m.started = true
		go m.runLoop()
	}
	m.mu.Unlock()
}

// Open navigates to the requested view and reveals the preloaded window only once fully rendered.
func (m *Manager) Open(nav tray.AdminNavigationAction) {
	m.mu.Lock()
	m.pendingNav = nav
	m.wantVisible = true
	if !m.started {
		m.started = true
		go m.runLoop()
		m.mu.Unlock()
		m.scheduleFallbackReveal(1200 * time.Millisecond)
		return
	}
	domReady := m.domReady
	m.mu.Unlock()

	if !domReady {
		// runLoop is already warming up; as soon as DOM finishes it will read m.pendingNav & m.wantVisible and reveal!
		m.scheduleFallbackReveal(1200 * time.Millisecond)
		return
	}

	navBytes, _ := json.Marshal(nav)
	m.dispatch(func() {
		m.applyWindowTheme(m.hwnd)
		m.chromium.Eval("if (window.handleNavigationAndReveal) { window.handleNavigationAndReveal(" + string(navBytes) + "); }")
	})
	m.scheduleFallbackReveal(550 * time.Millisecond)
}

func (m *Manager) scheduleFallbackReveal(delay time.Duration) {
	go func() {
		time.Sleep(delay)
		m.mu.Lock()
		want := m.wantVisible
		hwnd := m.hwnd
		m.mu.Unlock()
		if want && hwnd != 0 {
			vis, _, _ := procIsWindowVisible.Call(hwnd)
			if vis == 0 {
				m.dispatch(func() {
					m.revealWindowNow()
				})
			}
		}
	}()
}

func (m *Manager) Shutdown() {
	m.mu.Lock()
	m.quitting = true
	hwnd := m.hwnd
	m.mu.Unlock()
	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}
}

func (m *Manager) HWND() uintptr {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hwnd
}

func (m *Manager) EvalJS(js string) {
	m.dispatch(func() {
		if m.chromium != nil {
			m.chromium.Eval(js)
		}
	})
}

func (m *Manager) revealWindowNow() {
	m.mu.Lock()
	hwnd := m.hwnd
	want := m.wantVisible
	m.mu.Unlock()
	if hwnd == 0 || !want {
		return
	}
	m.applyWindowTheme(hwnd)
	if m.chromium != nil {
		_ = m.chromium.Show()
		m.chromium.Resize()
	}

	vis, _, _ := procIsWindowVisible.Call(hwnd)
	if vis == 0 {
		// Show at alpha=0 first so WebView2/DWM composites the dark frame invisibly before user sees a single pixel
		const gwlExStyle = ^uintptr(19) // -20 (GWL_EXSTYLE)
		const wsExLayered = uintptr(0x00080000)
		const lwaAlpha = uintptr(0x00000002)

		exStyle, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
		procSetWindowLongPtrW.Call(hwnd, gwlExStyle, exStyle|wsExLayered)
		procSetLayeredWindowAttrs.Call(hwnd, 0, 0, lwaAlpha)
		procShowWindow.Call(hwnd, swShow)
		if m.chromium != nil {
			_ = m.chromium.Show()
			m.chromium.Resize()
		}

		go func() {
			time.Sleep(55 * time.Millisecond)
			m.dispatch(func() {
				m.mu.Lock()
				stillWant := m.wantVisible
				m.mu.Unlock()
				if !stillWant {
					return
				}
				procSetLayeredWindowAttrs.Call(hwnd, 0, 255, lwaAlpha)
				curEx, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
				procSetWindowLongPtrW.Call(hwnd, gwlExStyle, curEx&^wsExLayered)
				procSetForegroundWindow.Call(hwnd)
				if m.chromium != nil {
					m.chromium.Focus()
				}
			})
		}()
		return
	}

	iconic, _, _ := procIsIconic.Call(hwnd)
	if iconic != 0 {
		procShowWindow.Call(hwnd, swRestore)
	} else {
		procShowWindow.Call(hwnd, swShow)
	}
	procSetForegroundWindow.Call(hwnd)
	if m.chromium != nil {
		m.chromium.Focus()
	}
}

func (m *Manager) applyWindowTheme(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	cfg := m.store.Get()
	pal := theme.Resolve(cfg.ThemeMode)
	if err := procDwmSetWindowAttribute.Find(); err == nil {
		darkVal := uint32(0)
		if pal.IsDark {
			darkVal = 1
		}
		procDwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&darkVal)), 4)
	}
	if m.chromium != nil && m.chromium.GetController() != nil {
		if c2 := m.chromium.GetController().GetICoreWebView2Controller2(); c2 != nil {
			_ = c2.PutDefaultBackgroundColor(edge.COREWEBVIEW2_COLOR{
				A: 255,
				R: pal.Bg.R,
				G: pal.Bg.G,
				B: pal.Bg.B,
			})
		}
	}
}

func adminWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	m := activeManager
	if m != nil && hwnd == m.hwnd {
		switch msg {
		case wmMove, wmMoving:
			if m.chromium != nil {
				_ = m.chromium.NotifyParentWindowPositionChanged()
			}
			return 0
		case wmSize:
			if m.chromium != nil {
				m.chromium.Resize()
			}
			return 0
		case wmActivate:
			if (wParam & 0xFFFF) != waInactive && m.chromium != nil {
				m.chromium.Focus()
			}
			return 0
		case wmClose:
			m.mu.Lock()
			quitting := m.quitting
			if !quitting {
				m.wantVisible = false
			}
			m.mu.Unlock()
			if !quitting {
				procShowWindow.Call(hwnd, swHide)
				return 0
			}
			procDestroyWindow.Call(hwnd)
			return 0
		case wmDestroy:
			procPostQuitMessage.Call(0)
			return 0
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func (m *Manager) runLoop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	_ = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	defer windows.CoUninitialize()

	m.threadID, _, _ = procGetCurrentThreadId.Call()

	var hInstance windows.Handle
	_ = windows.GetModuleHandleEx(0, nil, &hInstance)

	iconBig := tray.CreateHICON(tray.RenderIconImage(32, tray.IconStateDHCP))
	iconSmall := tray.CreateHICON(tray.RenderIconImage(16, tray.IconStateDHCP))
	defer func() {
		tray.DestroyHICON(iconBig)
		tray.DestroyHICON(iconSmall)
	}()

	cfg := m.store.Get()
	pal := theme.Resolve(cfg.ThemeMode)
	darkBrush, _, _ := procCreateSolidBrush.Call(uintptr(pal.Bg.ColorRef()))
	cursorArrow, _, _ := procLoadCursorW.Call(0, idcArrow)

	className, _ := windows.UTF16PtrFromString("WinIPChangerAdminWnd")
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
		lpfnWndProc:   windows.NewCallback(adminWndProc),
		hInstance:     hInstance,
		hIcon:         iconBig,
		hCursor:       cursorArrow,
		hbrBackground: darkBrush, // Dark background brush -> never flashes white!
		lpszClassName: className,
		hIconSm:       iconSmall,
	}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	// Compute DPI-aware fixed client dimensions (1260 x 790 logical DIPs)
	scale := tray.GetDPIScale()
	clientW := int32(1260.0*scale + 0.5)
	clientH := int32(790.0*scale + 0.5)

	screenW, _, _ := procGetSystemMetrics.Call(0)
	screenH, _, _ := procGetSystemMetrics.Call(1)
	if screenW > 200 && clientW > int32(screenW)-48 {
		clientW = int32(screenW) - 48
	}
	if screenH > 200 && clientH > int32(screenH)-72 {
		clientH = int32(screenH) - 72
	}

	rc := winRect{Left: 0, Top: 0, Right: clientW, Bottom: clientH}
	procAdjustWindowRect.Call(uintptr(unsafe.Pointer(&rc)), wsFixedWindow, 0)
	winW := rc.Right - rc.Left
	winH := rc.Bottom - rc.Top

	posX := (int32(screenW) - winW) / 2
	posY := (int32(screenH) - winH) / 2
	if posY < 16 {
		posY = 16
	}

	titlePtr, _ := windows.UTF16PtrFromString("WinIPChanger – Netzwerk-Profile verwalten")

	// Created WITHOUT WS_VISIBLE so it stays 100% hidden while WebView2 & HTML preload!
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(titlePtr)),
		wsFixedWindow,
		uintptr(posX),
		uintptr(posY),
		uintptr(winW),
		uintptr(winH),
		0, 0,
		uintptr(hInstance),
		0,
	)
	if hwnd == 0 {
		return
	}

	m.mu.Lock()
	m.hwnd = hwnd
	m.mu.Unlock()

	if iconBig != 0 {
		procSendMessageW.Call(hwnd, wmSetIcon, 1, iconBig)
	}
	if iconSmall != 0 {
		procSendMessageW.Call(hwnd, wmSetIcon, 0, iconSmall)
	}

	dataDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "WinIPChanger", "webview2")
	if customDir := os.Getenv("WINIPCHANGER_WV2_DIR"); customDir != "" {
		dataDir = customDir
	}
	_ = os.MkdirAll(dataDir, 0755)

	chromium := edge.NewChromium()
	chromium.DataPath = dataDir
	chromium.MessageCallback = m.onRPCMessage
	chromium.SetPermission(edge.CoreWebView2PermissionKindClipboardRead, edge.CoreWebView2PermissionStateAllow)
	m.chromium = chromium

	if !chromium.Embed(hwnd) {
		return
	}

	if settings, err := chromium.GetSettings(); err == nil && settings != nil {
		_ = settings.PutAreDefaultContextMenusEnabled(false)
		_ = settings.PutAreDevToolsEnabled(false)
	}

	// Set dark background color on WebView2 controller before first navigation!
	m.applyWindowTheme(hwnd)
	_ = chromium.Show()
	chromium.Resize()

	m.registerBindings()
	chromium.NavigateToString(embeddedHTML)

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 || msg.Message == wmQuit {
			break
		}
		if msg.Message == wmApp {
			m.mu.Lock()
			q := append([]func(){}, m.dispatchq...)
			m.dispatchq = nil
			m.mu.Unlock()
			for _, fn := range q {
				fn()
			}
			continue
		}
		root, _, _ := procGetAncestor.Call(msg.Hwnd, gaRoot)
		if isDlg, _, _ := procIsDialogMessageW.Call(root, uintptr(unsafe.Pointer(&msg))); isDlg != 0 {
			continue
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func (m *Manager) dispatch(fn func()) {
	m.mu.Lock()
	m.dispatchq = append(m.dispatchq, fn)
	tid := m.threadID
	m.mu.Unlock()
	if tid != 0 {
		procPostThreadMessageW.Call(tid, wmApp, 0, 0)
	}
}

func jsStr(v interface{}) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (m *Manager) bind(name string, fn interface{}) {
	m.mu.Lock()
	m.bindings[name] = fn
	m.mu.Unlock()

	script := "(function() { var name = " + jsStr(name) + ";" + `
		var RPC = window._rpc = (window._rpc || {nextSeq: 1});
		window[name] = function() {
		  var seq = RPC.nextSeq++;
		  var promise = new Promise(function(resolve, reject) {
			RPC[seq] = { resolve: resolve, reject: reject };
		  });
		  window.external.invoke(JSON.stringify({
			id: seq,
			method: name,
			params: Array.prototype.slice.call(arguments),
		  }));
		  return promise;
		};
	})();`
	m.chromium.Init(script)
}

func (m *Manager) onRPCMessage(raw string) {
	var d rpcMessage
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return
	}
	id := strconv.Itoa(d.ID)
	res, err := m.invokeBinding(d)
	if err != nil {
		m.dispatch(func() {
			m.chromium.Eval("window._rpc[" + id + "].reject(" + jsStr(err.Error()) + "); delete window._rpc[" + id + "];")
		})
		return
	}
	b, _ := json.Marshal(res)
	m.dispatch(func() {
		m.chromium.Eval("window._rpc[" + id + "].resolve(" + string(b) + "); delete window._rpc[" + id + "];")
	})
}

func (m *Manager) invokeBinding(d rpcMessage) (interface{}, error) {
	m.mu.Lock()
	fn, ok := m.bindings[d.Method]
	m.mu.Unlock()
	if !ok {
		return nil, nil
	}

	v := reflect.ValueOf(fn)
	numIn := v.Type().NumIn()
	if len(d.Params) != numIn {
		return nil, errors.New("argument count mismatch")
	}
	args := make([]reflect.Value, numIn)
	for i := 0; i < numIn; i++ {
		argPtr := reflect.New(v.Type().In(i))
		if err := json.Unmarshal(d.Params[i], argPtr.Interface()); err != nil {
			return nil, err
		}
		args[i] = argPtr.Elem()
	}

	errType := reflect.TypeOf((*error)(nil)).Elem()
	out := v.Call(args)
	switch len(out) {
	case 0:
		return nil, nil
	case 1:
		if out[0].Type().Implements(errType) {
			if out[0].Interface() != nil {
				return nil, out[0].Interface().(error)
			}
			return nil, nil
		}
		return out[0].Interface(), nil
	case 2:
		if out[1].Interface() != nil {
			return out[0].Interface(), out[1].Interface().(error)
		}
		return out[0].Interface(), nil
	default:
		return nil, nil
	}
}

func (m *Manager) registerBindings() {
	m.bind("backendGetInitialNav", func() tray.AdminNavigationAction {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.pendingNav
	})

	m.bind("backendMarkDOMReady", func() {
		m.mu.Lock()
		m.domReady = true
		want := m.wantVisible
		nav := m.pendingNav
		m.mu.Unlock()

		m.domReadyOnce.Do(func() {
			close(m.domReadyCh)
		})

		if want {
			navBytes, _ := json.Marshal(nav)
			m.dispatch(func() {
				m.chromium.Eval("if (window.handleNavigationAndReveal) { window.handleNavigationAndReveal(" + string(navBytes) + "); }")
			})
		}
	})

	m.bind("backendShowWindowNow", func() {
		m.dispatch(func() {
			m.revealWindowNow()
		})
	})

	m.bind("backendGetState", func() UIStateResponse {
		cfg := m.store.Get()
		adapters, _ := network.ListAdapters()
		activeMap := make(map[string]bool, len(cfg.Profiles))
		for _, p := range cfg.Profiles {
			if network.IsProfileActive(adapters, p) {
				activeMap[p.ID] = true
			}
		}
		return UIStateResponse{
			Profiles:          cfg.Profiles,
			Adapters:          adapters,
			ActiveIDs:         activeMap,
			Elevated:          network.IsElevated(),
			Autostart:         autostart.IsEnabled(),
			TrayPinned:        tray.IsTrayIconPromoted(),
			ThemeMode:         cfg.ThemeMode,
			FlushDNSOnSwitch:  cfg.FlushDNSOnSwitch,
			PingCheckOnSwitch: cfg.PingCheckOnSwitch,
			ConfigPath:        m.store.Path(),
			Palette:           theme.Resolve(cfg.ThemeMode),
		}
	})

	m.bind("backendSaveProfile", func(p config.Profile) (config.Profile, error) {
		saved, err := m.store.UpsertProfile(p)
		if err != nil {
			return p, err
		}
		if m.trayCtrl != nil {
			m.trayCtrl.PostRefresh()
		}
		return saved, nil
	})

	m.bind("backendDeleteProfile", func(id string) error {
		err := m.store.DeleteProfile(id)
		if m.trayCtrl != nil {
			m.trayCtrl.PostRefresh()
		}
		return err
	})

	m.bind("backendConfirmDelete", func(name string) bool {
		return tray.ConfirmBox(m.hwnd, "Profil löschen", fmt.Sprintf("Möchtest du das Profil „%s“ wirklich löschen?", name))
	})

	m.bind("backendReorderProfiles", func(ids []string) error {
		err := m.store.ReorderProfiles(ids)
		if m.trayCtrl != nil {
			m.trayCtrl.PostRefresh()
		}
		return err
	})

	m.bind("backendApplyProfile", func(id string) (network.SwitchResult, error) {
		p, ok := m.store.GetProfile(id)
		if !ok {
			return network.SwitchResult{}, fmt.Errorf("Profil nicht gefunden")
		}
		cfg := m.store.Get()
		res := network.ApplyProfile(p, cfg.FlushDNSOnSwitch, cfg.PingCheckOnSwitch)
		if m.trayCtrl != nil {
			m.trayCtrl.SetStatus(res.Message, res.Success)
		}
		return res, nil
	})

	m.bind("backendUpdateSettings", func(themeMode string, flushDNS, pingCheck bool) error {
		err := m.store.UpdateSettings(themeMode, flushDNS, pingCheck)
		m.applyWindowTheme(m.hwnd)
		if m.trayCtrl != nil {
			m.trayCtrl.PostRefresh()
		}
		return err
	})

	m.bind("backendSetAutostart", func(enable bool) error {
		return autostart.SetEnabled(enable)
	})

	m.bind("backendSetTrayPinned", func(enable bool) bool {
		ok := tray.SetTrayIconPromoted(enable)
		if m.trayCtrl != nil {
			m.trayCtrl.PostReAdd()
		}
		return ok
	})

	m.bind("backendFlushDNS", func() bool {
		ok := network.FlushDNSCache()
		if m.trayCtrl != nil && ok {
			m.trayCtrl.SetStatus("DNS-Cache geleert", true)
		}
		return ok
	})

	m.bind("backendCopyText", func(txt string) bool {
		return winutil.CopyToClipboard(txt)
	})

	m.bind("backendImportProfiles", func() (int, error) {
		path := winutil.OpenJSONFileDialog(m.hwnd)
		if path == "" {
			return 0, nil
		}
		n, err := m.store.ImportFromFile(path, false)
		if err != nil {
			return 0, err
		}
		if m.trayCtrl != nil {
			m.trayCtrl.PostRefresh()
		}
		return n, nil
	})

	m.bind("backendExportProfiles", func() (bool, error) {
		path := winutil.SaveJSONFileDialog(m.hwnd, "winipchanger-profile.json")
		if path == "" {
			return false, nil
		}
		if err := m.store.ExportToFile(path); err != nil {
			return false, err
		}
		return true, nil
	})
}
