package network

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"winipchanger/internal/config"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	gaaFlagIncludePrefix   = 0x0010
	gaaFlagIncludeGateways = 0x0080
	ipAdapterDHCPEnabled   = 0x0004
	ifTypeEthernetCsmacd   = 6
	ifTypeIEEE80211        = 71
	createNoWindow         = 0x08000000
	seeMaskNoCloseProcess  = 0x00000040
)

var (
	modDnsapi                 = windows.NewLazySystemDLL("dnsapi.dll")
	procDnsFlushResolverCache = modDnsapi.NewProc("DnsFlushResolverCache")

	modIphlpapi        = windows.NewLazySystemDLL("iphlpapi.dll")
	procIcmpCreateFile = modIphlpapi.NewProc("IcmpCreateFile")
	procIcmpClose      = modIphlpapi.NewProc("IcmpCloseHandle")
	procIcmpSendEcho   = modIphlpapi.NewProc("IcmpSendEcho")

	modShell32          = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteExW = modShell32.NewProc("ShellExecuteExW")
)

type IPv4Entry struct {
	IP         string `json:"ip"`
	SubnetMask string `json:"subnetMask"`
	PrefixLen  int    `json:"prefixLen"`
}

type AdapterInfo struct {
	Name        string      `json:"name"`        // e.g. "Ethernet", "Ethernet 2", "WLAN"
	Description string      `json:"description"` // e.g. "Intel(R) I211 Gigabit Network Connection"
	GUID        string      `json:"guid"`        // "{...}"
	IfIndex     uint32      `json:"ifIndex"`
	MAC         string      `json:"mac"`
	Connected   bool        `json:"connected"`
	IsWireless  bool        `json:"isWireless"`
	IsVirtual   bool        `json:"isVirtual"`
	DHCPEnabled bool        `json:"dhcpEnabled"`
	DNSAuto     bool        `json:"dnsAuto"`
	PrimaryIP   string      `json:"primaryIp"`
	PrimaryMask string      `json:"primaryMask"`
	Gateway     string      `json:"gateway"`
	DNS1        string      `json:"dns1"`
	DNS2        string      `json:"dns2"`
	IPs         []IPv4Entry `json:"ips"`
}

func (a AdapterInfo) HasIP(ip string) bool {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return false
	}
	if a.PrimaryIP == ip {
		return true
	}
	for _, entry := range a.IPs {
		if entry.IP == ip {
			return true
		}
	}
	return false
}

type SwitchResult struct {
	Success     bool   `json:"success"`
	Message     string `json:"message"`
	GatewayPing int    `json:"gatewayPing"` // -1 if not pinged / unreachable, >= 0 ms if reachable
	PingTarget  string `json:"pingTarget"`
	Disconnected bool  `json:"disconnected"`
}

// IsElevated checks if the current process has Administrator privileges.
func IsElevated() bool {
	var token windows.Token
	err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token)
	if err != nil {
		return false
	}
	defer token.Close()
	return token.IsElevated()
}

var mockAdaptersOverride []AdapterInfo

// SetMockAdapters overrides ListAdapters (used only for automated tests & documentation screenshots).
func SetMockAdapters(list []AdapterInfo) {
	mockAdaptersOverride = list
}

// ListAdapters enumerates all Ethernet and Wi-Fi network adapters in < 2ms via Win32 IP Helper + Registry fallback.
func ListAdapters() ([]AdapterInfo, error) {
	if len(mockAdaptersOverride) > 0 {
		cp := make([]AdapterInfo, len(mockAdaptersOverride))
		copy(cp, mockAdaptersOverride)
		return cp, nil
	}
	flags := uint32(gaaFlagIncludePrefix | gaaFlagIncludeGateways)
	size := uint32(32768)
	var buf []byte
	for i := 0; i < 3; i++ {
		buf = make([]byte, size)
		err := windows.GetAdaptersAddresses(windows.AF_INET, flags, 0, (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])), &size)
		if err == nil {
			break
		}
		if !errors.Is(err, windows.ERROR_BUFFER_OVERFLOW) {
			return nil, err
		}
	}

	var adapters []AdapterInfo
	for aa := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])); aa != nil; aa = aa.Next {
		if aa.IfType != ifTypeEthernetCsmacd && aa.IfType != ifTypeIEEE80211 {
			continue
		}
		name := windows.UTF16PtrToString(aa.FriendlyName)
		desc := windows.UTF16PtrToString(aa.Description)
		guid := bytePtrToString(aa.AdapterName)

		// Skip internal filter/miniport pseudo-interfaces
		descLower := strings.ToLower(desc)
		if strings.Contains(descLower, "kernel debug") || strings.Contains(descLower, "wan miniport") {
			continue
		}

		isVirt := strings.Contains(descLower, "vmware") ||
			strings.Contains(descLower, "virtualbox") ||
			strings.Contains(descLower, "hyper-v") ||
			strings.Contains(descLower, "vethernet") ||
			strings.Contains(descLower, "tap-windows") ||
			strings.Contains(descLower, "wintun")

		var macParts []string
		for i := uint32(0); i < aa.PhysicalAddressLength && i < uint32(len(aa.PhysicalAddress)); i++ {
			macParts = append(macParts, fmt.Sprintf("%02X", aa.PhysicalAddress[i]))
		}

		info := AdapterInfo{
			Name:        name,
			Description: desc,
			GUID:        guid,
			IfIndex:     aa.IfIndex,
			MAC:         strings.Join(macParts, ":"),
			Connected:   aa.OperStatus == windows.IfOperStatusUp,
			IsWireless:  aa.IfType == ifTypeIEEE80211,
			IsVirtual:   isVirt,
			DHCPEnabled: (aa.Flags & ipAdapterDHCPEnabled) != 0,
			PrimaryMask: config.DefaultSubnetMask,
		}

		// Collect Unicast IPv4 addresses
		var apipaFallback *IPv4Entry
		for ua := aa.FirstUnicastAddress; ua != nil; ua = ua.Next {
			ip := sockaddrToIPv4(ua.Address)
			if ip == nil {
				continue
			}
			ipStr := ip.String()
			prefix := int(ua.OnLinkPrefixLength)
			if prefix <= 0 || prefix > 32 {
				prefix = 24
			}
			m := net.CIDRMask(prefix, 32)
			maskStr := fmt.Sprintf("%d.%d.%d.%d", m[0], m[1], m[2], m[3])
			entry := IPv4Entry{
				IP:         ipStr,
				SubnetMask: maskStr,
				PrefixLen:  prefix,
			}
			if strings.HasPrefix(ipStr, "169.254.") {
				if apipaFallback == nil {
					apipaFallback = &entry
				}
				continue
			}
			info.IPs = append(info.IPs, entry)
		}

		// Gateway
		for gw := aa.FirstGatewayAddress; gw != nil; gw = gw.Next {
			if ip := sockaddrToIPv4(gw.Address); ip != nil && !ip.IsUnspecified() {
				info.Gateway = ip.String()
				break
			}
		}

		// DNS servers
		for dns := aa.FirstDnsServerAddress; dns != nil; dns = dns.Next {
			if ip := sockaddrToIPv4(dns.Address); ip != nil {
				if info.DNS1 == "" {
					info.DNS1 = ip.String()
				} else if info.DNS2 == "" && ip.String() != info.DNS1 {
					info.DNS2 = ip.String()
					break
				}
			}
		}

		// Enrich with Registry TCP/IP config (especially essential for disconnected adapters & static DNS flag)
		enrichFromRegistry(&info)

		// If multiple IPs exist and a gateway is configured, put the IP in the gateway's subnet first
		if len(info.IPs) > 1 && info.Gateway != "" {
			gwIP := net.ParseIP(info.Gateway).To4()
			if gwIP != nil {
				for idx := 1; idx < len(info.IPs); idx++ {
					candIP := net.ParseIP(info.IPs[idx].IP).To4()
					m := net.CIDRMask(info.IPs[idx].PrefixLen, 32)
					if candIP != nil && candIP.Mask(m).Equal(gwIP.Mask(m)) {
						// Move matching gateway-subnet IP to index 0
						match := info.IPs[idx]
						copy(info.IPs[1:idx+1], info.IPs[0:idx])
						info.IPs[0] = match
						break
					}
				}
			}
		}

		if len(info.IPs) > 0 {
			info.PrimaryIP = info.IPs[0].IP
			info.PrimaryMask = info.IPs[0].SubnetMask
		} else if info.PrimaryIP == "" && apipaFallback != nil && info.Connected {
			info.PrimaryIP = apipaFallback.IP
			info.PrimaryMask = apipaFallback.SubnetMask
		}

		if info.PrimaryMask == "" {
			info.PrimaryMask = config.DefaultSubnetMask
		}

		adapters = append(adapters, info)
	}

	// Sort: Physical adapters first, then Connected first, then alphabetical by Name
	sort.Slice(adapters, func(i, j int) bool {
		if adapters[i].IsVirtual != adapters[j].IsVirtual {
			return !adapters[i].IsVirtual
		}
		if adapters[i].Connected != adapters[j].Connected {
			return adapters[i].Connected
		}
		return adapters[i].Name < adapters[j].Name
	})

	return adapters, nil
}

func enrichFromRegistry(info *AdapterInfo) {
	if info.GUID == "" {
		return
	}
	keyPath := `SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces\` + info.GUID
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, keyPath, registry.QUERY_VALUE)
	if err != nil {
		return
	}
	defer k.Close()

	if v, _, err := k.GetIntegerValue("EnableDHCP"); err == nil {
		info.DHCPEnabled = (v == 1)
	}

	ns, _, _ := k.GetStringValue("NameServer")
	ns = strings.TrimSpace(ns)
	info.DNSAuto = (ns == "")
	if ns != "" && info.DNS1 == "" {
		parts := strings.FieldsFunc(ns, func(r rune) bool {
			return r == ',' || r == ' ' || r == ';'
		})
		if len(parts) > 0 {
			info.DNS1 = parts[0]
		}
		if len(parts) > 1 {
			info.DNS2 = parts[1]
		}
	}

	// When cable is unplugged on a static IP interface, read configured static IP/Mask/GW from Registry
	if !info.DHCPEnabled && len(info.IPs) == 0 {
		ips, _, _ := k.GetStringsValue("IPAddress")
		masks, _, _ := k.GetStringsValue("SubnetMask")
		for idx, ip := range ips {
			ip = strings.TrimSpace(ip)
			if ip == "" || ip == "0.0.0.0" {
				continue
			}
			mask := config.DefaultSubnetMask
			if idx < len(masks) && strings.TrimSpace(masks[idx]) != "" {
				mask = strings.TrimSpace(masks[idx])
			}
			pref := config.MaskToPrefixLength(mask)
			if pref == 0 {
				pref = 24
			}
			info.IPs = append(info.IPs, IPv4Entry{
				IP:         ip,
				SubnetMask: mask,
				PrefixLen:  pref,
			})
		}
		if info.Gateway == "" {
			gws, _, _ := k.GetStringsValue("DefaultGateway")
			for _, gw := range gws {
				gw = strings.TrimSpace(gw)
				if gw != "" && gw != "0.0.0.0" {
					info.Gateway = gw
					break
				}
			}
		}
	}
}

func FindAdapterForProfile(adapters []AdapterInfo, p config.Profile) (AdapterInfo, bool) {
	for _, a := range adapters {
		if strings.EqualFold(a.Name, p.AdapterName) {
			return a, true
		}
	}
	if p.AdapterDesc != "" {
		for _, a := range adapters {
			if strings.EqualFold(a.Description, p.AdapterDesc) {
				return a, true
			}
		}
	}
	return AdapterInfo{}, false
}

// IsProfileActive checks if the given profile currently matches the live adapter configuration.
func IsProfileActive(adapters []AdapterInfo, p config.Profile) bool {
	a, ok := FindAdapterForProfile(adapters, p)
	if !ok {
		return false
	}
	switch p.Mode {
	case "dhcp":
		return a.DHCPEnabled
	case "alias":
		return a.HasIP(p.IPAddress)
	default: // "static"
		if a.DHCPEnabled || !a.HasIP(p.IPAddress) {
			return false
		}
		for _, ex := range p.ExtraIPs {
			if !a.HasIP(ex.IPAddress) {
				return false
			}
		}
		if len(a.IPs) > 0 && len(a.IPs) != 1+len(p.ExtraIPs) {
			return false
		}
		return true
	}
}

// ApplyProfile switches a network adapter to the given profile (elevating automatically if needed).
func ApplyProfile(p config.Profile, globalFlushDNS, globalPing bool) SwitchResult {
	adapters, _ := ListAdapters()
	targetAdapter, found := FindAdapterForProfile(adapters, p)
	adapterName := p.AdapterName
	if found {
		adapterName = targetAdapter.Name
	}

	if !IsElevated() {
		if err := runSelfElevated("--apply-profile", p.ID); err != nil {
			return SwitchResult{
				Success: false,
				Message: fmt.Sprintf("Admin-Bestätigung abgebrochen oder fehlgeschlagen: %v", err),
			}
		}
	} else {
		p.AdapterName = adapterName
		if err := applyProfileElevated(p, targetAdapter, found); err != nil {
			return SwitchResult{
				Success: false,
				Message: err.Error(),
			}
		}
	}

	if p.FlushDNS || globalFlushDNS {
		FlushDNSCache()
	}

	// Refresh adapter status after change
	time.Sleep(150 * time.Millisecond)
	adaptersAfter, _ := ListAdapters()
	afterAdapter, _ := FindAdapterForProfile(adaptersAfter, p)

	if !afterAdapter.Connected {
		return SwitchResult{
			Success:      true,
			Disconnected: true,
			GatewayPing:  -1,
			Message:      fmt.Sprintf("Profil „%s“ auf %s gesetzt (Kabel aktuell getrennt)", p.Name, adapterName),
		}
	}

	if p.PingGateway || globalPing {
		pingTarget := p.Gateway
		if pingTarget == "" && afterAdapter.Gateway != "" {
			pingTarget = afterAdapter.Gateway
		}
		if pingTarget != "" {
			if rtt, ok := PingIPv4(pingTarget, 900); ok {
				return SwitchResult{
					Success:     true,
					GatewayPing: rtt,
					PingTarget:  pingTarget,
					Message:     fmt.Sprintf("„%s“ aktiv – Gateway %s erreichbar (%d ms)", p.Name, pingTarget, rtt),
				}
			}
			return SwitchResult{
				Success:     true,
				GatewayPing: -1,
				PingTarget:  pingTarget,
				Message:     fmt.Sprintf("„%s“ aktiv (Gateway %s antwortet nicht auf Ping)", p.Name, pingTarget),
			}
		}
	}

	return SwitchResult{
		Success:     true,
		GatewayPing: -1,
		Message:     fmt.Sprintf("Profil „%s“ erfolgreich aktiviert", p.Name),
	}
}

// ApplyDHCP switches the specified adapter back to automatic IP + DNS (DHCP).
func ApplyDHCP(adapterName string, flushDNS bool) SwitchResult {
	if !IsElevated() {
		if err := runSelfElevated("--apply-dhcp", adapterName); err != nil {
			return SwitchResult{
				Success: false,
				Message: fmt.Sprintf("Admin-Bestätigung abgebrochen: %v", err),
			}
		}
	} else {
		if err := ApplyDHCPElevated(adapterName); err != nil {
			return SwitchResult{
				Success: false,
				Message: err.Error(),
			}
		}
	}

	if flushDNS {
		FlushDNSCache()
	}

	time.Sleep(250 * time.Millisecond)
	adapters, _ := ListAdapters()
	for _, a := range adapters {
		if strings.EqualFold(a.Name, adapterName) {
			if !a.Connected {
				return SwitchResult{
					Success:      true,
					Disconnected: true,
					GatewayPing:  -1,
					Message:      fmt.Sprintf("%s auf DHCP umgestellt (Kabel getrennt)", adapterName),
				}
			}
			if a.PrimaryIP != "" {
				return SwitchResult{
					Success:     true,
					GatewayPing: -1,
					Message:     fmt.Sprintf("%s auf DHCP (%s)", adapterName, a.PrimaryIP),
				}
			}
			break
		}
	}
	return SwitchResult{
		Success:     true,
		GatewayPing: -1,
		Message:     fmt.Sprintf("%s auf Automatisch (DHCP) gestellt", adapterName),
	}
}

// ApplyProfileDirect is called by CLI "--apply-profile <id>" when spawned elevated.
func ApplyProfileDirect(p config.Profile) error {
	adapters, _ := ListAdapters()
	targetAdapter, found := FindAdapterForProfile(adapters, p)
	if found {
		p.AdapterName = targetAdapter.Name
	}
	return applyProfileElevated(p, targetAdapter, found)
}

func ApplyDHCPElevated(adapterName string) error {
	// Note: netsh returns exit code 1 if DHCP is already enabled on some Windows builds; check state afterward.
	_ = runNetsh(fmt.Sprintf(`netsh interface ipv4 set address name="%s" source=dhcp`, adapterName))
	_ = runNetsh(fmt.Sprintf(`netsh interface ipv4 set dnsservers name="%s" source=dhcp`, adapterName))
	return nil
}

func applyProfileElevated(p config.Profile, current AdapterInfo, found bool) error {
	name := p.AdapterName
	if p.Mode == "dhcp" {
		return ApplyDHCPElevated(name)
	}

	mask := config.NormalizeSubnetMask(p.SubnetMask)

	if p.Mode == "alias" {
		// Alias mode: preserve current IP connection and add p.IPAddress as secondary IP!
		// On Windows, if the interface is currently DHCP, convert current DHCP lease to static primary first.
		if found && current.DHCPEnabled && current.PrimaryIP != "" {
			curMask := current.PrimaryMask
			if curMask == "" {
				curMask = config.DefaultSubnetMask
			}
			if current.Gateway != "" {
				if err := runNetsh(fmt.Sprintf(`netsh interface ipv4 set address name="%s" static %s %s %s 1`,
					name, current.PrimaryIP, curMask, current.Gateway)); err != nil {
					return fmt.Errorf("konnte bestehende Verbindung nicht fixieren: %w", err)
				}
			} else {
				if err := runNetsh(fmt.Sprintf(`netsh interface ipv4 set address name="%s" static %s %s`,
					name, current.PrimaryIP, curMask)); err != nil {
					return fmt.Errorf("konnte bestehende Verbindung nicht fixieren: %w", err)
				}
			}
			if current.DNS1 != "" {
				_ = runNetsh(fmt.Sprintf(`netsh interface ipv4 set dnsservers name="%s" static %s primary validate=no`, name, current.DNS1))
				if current.DNS2 != "" {
					_ = runNetsh(fmt.Sprintf(`netsh interface ipv4 add dnsservers name="%s" %s index=2 validate=no`, name, current.DNS2))
				}
			}
		} else if found && current.DHCPEnabled && current.PrimaryIP == "" {
			// Disconnected DHCP interface -> just set static directly
			if err := setPrimaryStatic(name, p.IPAddress, mask, p.Gateway); err != nil {
				return err
			}
			return applyDNSAndExtras(p)
		}

		// Add alias IP if not already bound
		if !current.HasIP(p.IPAddress) {
			if err := runNetsh(fmt.Sprintf(`netsh interface ipv4 add address name="%s" %s %s`, name, p.IPAddress, mask)); err != nil {
				return fmt.Errorf("Zweit-IP konnte nicht hinzugefügt werden: %w", err)
			}
		}
		for _, ex := range p.ExtraIPs {
			if !current.HasIP(ex.IPAddress) {
				_ = runNetsh(fmt.Sprintf(`netsh interface ipv4 add address name="%s" %s %s`, name, ex.IPAddress, config.NormalizeSubnetMask(ex.SubnetMask)))
			}
		}
		return nil
	}

	// Standard "static" mode
	if err := setPrimaryStatic(name, p.IPAddress, mask, p.Gateway); err != nil {
		return err
	}
	return applyDNSAndExtras(p)
}

func setPrimaryStatic(adapterName, ip, mask, gateway string) error {
	var cmd string
	if gateway != "" {
		cmd = fmt.Sprintf(`netsh interface ipv4 set address name="%s" static %s %s %s 1`, adapterName, ip, mask, gateway)
	} else {
		cmd = fmt.Sprintf(`netsh interface ipv4 set address name="%s" static %s %s none`, adapterName, ip, mask)
	}
	if err := runNetsh(cmd); err != nil {
		// Fallback without "none" keyword for older builds if gateway is empty
		if gateway == "" {
			cmd2 := fmt.Sprintf(`netsh interface ipv4 set address name="%s" static %s %s`, adapterName, ip, mask)
			if err2 := runNetsh(cmd2); err2 == nil {
				return nil
			}
		}
		return fmt.Errorf("IP-Änderung auf %s fehlgeschlagen: %w", adapterName, err)
	}
	return nil
}

func applyDNSAndExtras(p config.Profile) error {
	name := p.AdapterName
	if p.DNSAuto || (p.DNS1 == "" && p.DNS2 == "") {
		_ = runNetsh(fmt.Sprintf(`netsh interface ipv4 set dnsservers name="%s" source=dhcp`, name))
	} else {
		primaryDNS := p.DNS1
		secondaryDNS := p.DNS2
		if primaryDNS == "" {
			primaryDNS = secondaryDNS
			secondaryDNS = ""
		}
		if err := runNetsh(fmt.Sprintf(`netsh interface ipv4 set dnsservers name="%s" static %s primary validate=no`, name, primaryDNS)); err != nil {
			return fmt.Errorf("DNS-Änderung fehlgeschlagen: %w", err)
		}
		if secondaryDNS != "" {
			_ = runNetsh(fmt.Sprintf(`netsh interface ipv4 add dnsservers name="%s" %s index=2 validate=no`, name, secondaryDNS))
		}
	}

	for _, ex := range p.ExtraIPs {
		_ = runNetsh(fmt.Sprintf(`netsh interface ipv4 add address name="%s" %s %s`,
			name, ex.IPAddress, config.NormalizeSubnetMask(ex.SubnetMask)))
	}
	return nil
}

func runNetsh(cmdLine string) error {
	cmd := exec.Command("netsh")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
		CmdLine:       cmdLine,
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%s", msg)
		}
		return err
	}
	return nil
}

// FlushDNSCache flushes the Windows DNS resolver cache in-process via dnsapi.dll.
func FlushDNSCache() bool {
	r, _, _ := procDnsFlushResolverCache.Call()
	return r != 0
}

// PingIPv4 sends an ICMPv4 Echo Request via iphlpapi.dll and returns RTT in milliseconds.
func PingIPv4(ipStr string, timeoutMs uint32) (int, bool) {
	ip := net.ParseIP(strings.TrimSpace(ipStr)).To4()
	if ip == nil {
		return -1, false
	}
	handle, _, _ := procIcmpCreateFile.Call()
	if handle == 0 || handle == ^uintptr(0) {
		return -1, false
	}
	defer procIcmpClose.Call(handle)

	destAddr := binary.LittleEndian.Uint32(ip)
	sendData := []byte("WinIPChangerPing")
	replyBuf := make([]byte, 256)

	ret, _, _ := procIcmpSendEcho.Call(
		handle,
		uintptr(destAddr),
		uintptr(unsafe.Pointer(&sendData[0])),
		uintptr(len(sendData)),
		0,
		uintptr(unsafe.Pointer(&replyBuf[0])),
		uintptr(len(replyBuf)),
		uintptr(timeoutMs),
	)
	if ret == 0 {
		return -1, false
	}
	// ICMP_ECHO_REPLY: Address (4), Status (4), RoundTripTime (4)
	status := binary.LittleEndian.Uint32(replyBuf[4:8])
	if status != 0 { // IP_SUCCESS == 0
		return -1, false
	}
	rtt := int(binary.LittleEndian.Uint32(replyBuf[8:12]))
	return rtt, true
}

type shellExecuteInfoW struct {
	cbSize       uint32
	fMask        uint32
	hwnd         uintptr
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     uintptr
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    uintptr
	dwHotKey     uint32
	hIconMonitor uintptr
	hProcess     windows.Handle
}

// RunSelfElevated launches this executable with "runas" UAC elevation and waits for completion.
func RunSelfElevated(args ...string) error {
	return runSelfElevated(args...)
}

func runSelfElevated(args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	var quoted []string
	for _, a := range args {
		quoted = append(quoted, syscall.EscapeArg(a))
	}
	paramStr := strings.Join(quoted, " ")

	verbPtr, _ := windows.UTF16PtrFromString("runas")
	filePtr, _ := windows.UTF16PtrFromString(exe)
	paramPtr, _ := windows.UTF16PtrFromString(paramStr)

	sei := shellExecuteInfoW{
		fMask:        seeMaskNoCloseProcess,
		lpVerb:       verbPtr,
		lpFile:       filePtr,
		lpParameters: paramPtr,
		nShow:        windows.SW_HIDE,
	}
	sei.cbSize = uint32(unsafe.Sizeof(sei))

	r, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if r == 0 {
		return callErr
	}
	if sei.hProcess != 0 {
		defer windows.CloseHandle(sei.hProcess)
		_, _ = windows.WaitForSingleObject(sei.hProcess, 15000)
		var exitCode uint32
		if err := windows.GetExitCodeProcess(sei.hProcess, &exitCode); err == nil && exitCode != 0 {
			return fmt.Errorf("Exit-Code %d", exitCode)
		}
	}
	return nil
}

func sockaddrToIPv4(sa windows.SocketAddress) net.IP {
	if sa.Sockaddr == nil {
		return nil
	}
	if sa.Sockaddr.Addr.Family != windows.AF_INET {
		return nil
	}
	raw := (*windows.RawSockaddrInet4)(unsafe.Pointer(sa.Sockaddr))
	return net.IPv4(raw.Addr[0], raw.Addr[1], raw.Addr[2], raw.Addr[3])
}

func bytePtrToString(p *byte) string {
	if p == nil {
		return ""
	}
	var b []byte
	for i := uintptr(0); i < 256; i++ {
		c := *(*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(p)) + i))
		if c == 0 {
			break
		}
		b = append(b, c)
	}
	return string(b)
}
