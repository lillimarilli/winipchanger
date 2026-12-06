package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const DefaultSubnetMask = "255.255.255.0"

// IPAlias represents an additional secondary IP + Subnet Mask for a profile.
type IPAlias struct {
	IPAddress  string `json:"ipAddress"`
	SubnetMask string `json:"subnetMask"`
}

// Profile represents a saved network configuration profile.
type Profile struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Color       string    `json:"color"`       // Hex color tag, e.g. "#38BDF8"
	AdapterName string    `json:"adapterName"` // Windows FriendlyName, e.g. "Ethernet", "WLAN"
	AdapterDesc string    `json:"adapterDesc"` // Hardware description for fallback matching on import
	Mode        string    `json:"mode"`        // "static", "alias" (keep existing IP + add this), or "dhcp"
	IPAddress   string    `json:"ipAddress"`
	SubnetMask  string    `json:"subnetMask"`
	Gateway     string    `json:"gateway"`
	DNSAuto     bool      `json:"dnsAuto"`
	DNS1        string    `json:"dns1"`
	DNS2        string    `json:"dns2"`
	ExtraIPs    []IPAlias `json:"extraIps,omitempty"`
	FlushDNS    bool      `json:"flushDns"`
	PingGateway bool      `json:"pingGateway"`
}

// AppConfig holds global application settings and all saved profiles.
type AppConfig struct {
	ThemeMode         string    `json:"themeMode"` // "taskbar" (auto match Windows taskbar/accent) or "dark" (flat dark gray)
	FlushDNSOnSwitch  bool      `json:"flushDnsOnSwitch"`
	PingCheckOnSwitch bool      `json:"pingCheckOnSwitch"`
	Profiles          []Profile `json:"profiles"`
}

// Store provides thread-safe access to AppConfig persistence.
type Store struct {
	mu   sync.RWMutex
	path string
	cfg  AppConfig
}

func NewID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func ConfigFilePath() string {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		exe, err := os.Executable()
		if err == nil {
			return filepath.Join(filepath.Dir(exe), "config.json")
		}
		return "config.json"
	}
	return filepath.Join(appData, "WinIPChanger", "config.json")
}

func DefaultConfig() AppConfig {
	return AppConfig{
		ThemeMode:         "taskbar",
		FlushDNSOnSwitch:  true,
		PingCheckOnSwitch: true,
		Profiles:          []Profile{},
	}
}

func NewStore() (*Store, error) {
	return NewStoreAt(ConfigFilePath())
}

func NewStoreAt(path string) (*Store, error) {
	s := &Store{
		path: path,
		cfg:  DefaultConfig(),
	}
	if err := s.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return s, err
	}
	return s, nil
}

func (s *Store) Path() string {
	return s.path
}

func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.cfg = DefaultConfig()
			return s.saveLocked()
		}
		return err
	}

	cfg := DefaultConfig()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return err
	}
	if cfg.ThemeMode == "" {
		cfg.ThemeMode = "taskbar"
	}
	for i := range cfg.Profiles {
		NormalizeProfile(&cfg.Profiles[i])
	}
	s.cfg = cfg
	return nil
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *Store) Get() AppConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := s.cfg
	cp.Profiles = make([]Profile, len(s.cfg.Profiles))
	copy(cp.Profiles, s.cfg.Profiles)
	for i := range cp.Profiles {
		if len(s.cfg.Profiles[i].ExtraIPs) > 0 {
			cp.Profiles[i].ExtraIPs = make([]IPAlias, len(s.cfg.Profiles[i].ExtraIPs))
			copy(cp.Profiles[i].ExtraIPs, s.cfg.Profiles[i].ExtraIPs)
		}
	}
	return cp
}

func (s *Store) GetProfile(id string) (Profile, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.cfg.Profiles {
		if p.ID == id {
			return p, true
		}
	}
	return Profile{}, false
}

func (s *Store) UpsertProfile(p Profile) (Profile, error) {
	NormalizeProfile(&p)
	if err := ValidateProfile(p); err != nil {
		return p, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	updated := false
	for i := range s.cfg.Profiles {
		if s.cfg.Profiles[i].ID == p.ID {
			s.cfg.Profiles[i] = p
			updated = true
			break
		}
	}
	if !updated {
		s.cfg.Profiles = append(s.cfg.Profiles, p)
	}
	return p, s.saveLocked()
}

func (s *Store) DeleteProfile(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]Profile, 0, len(s.cfg.Profiles))
	for _, p := range s.cfg.Profiles {
		if p.ID != id {
			out = append(out, p)
		}
	}
	s.cfg.Profiles = out
	return s.saveLocked()
}

func (s *Store) ReorderProfiles(ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	byID := make(map[string]Profile, len(s.cfg.Profiles))
	for _, p := range s.cfg.Profiles {
		byID[p.ID] = p
	}
	out := make([]Profile, 0, len(s.cfg.Profiles))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if p, ok := byID[id]; ok && !seen[id] {
			out = append(out, p)
			seen[id] = true
		}
	}
	for _, p := range s.cfg.Profiles {
		if !seen[p.ID] {
			out = append(out, p)
		}
	}
	s.cfg.Profiles = out
	return s.saveLocked()
}

func (s *Store) UpdateSettings(themeMode string, flushDNS, pingCheck bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if themeMode == "dark" || themeMode == "taskbar" {
		s.cfg.ThemeMode = themeMode
	}
	s.cfg.FlushDNSOnSwitch = flushDNS
	s.cfg.PingCheckOnSwitch = pingCheck
	return s.saveLocked()
}

func (s *Store) ExportToFile(filePath string) error {
	cfg := s.Get()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filePath, data, 0644)
}

func (s *Store) ImportFromFile(filePath string, replace bool) (int, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return 0, err
	}

	// Accept either full AppConfig JSON or an array of Profile JSON
	var imported AppConfig
	if err := json.Unmarshal(data, &imported); err != nil || (imported.Profiles == nil && imported.ThemeMode == "") {
		var list []Profile
		if err2 := json.Unmarshal(data, &list); err2 != nil {
			return 0, fmt.Errorf("ungültiges JSON-Format: %w", err)
		}
		imported.Profiles = list
	}

	valid := make([]Profile, 0, len(imported.Profiles))
	for _, p := range imported.Profiles {
		NormalizeProfile(&p)
		if err := ValidateProfile(p); err != nil {
			return 0, fmt.Errorf("Profil %q ungültig: %w", p.Name, err)
		}
		valid = append(valid, p)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if replace {
		s.cfg.Profiles = valid
	} else {
		existingIDs := make(map[string]int, len(s.cfg.Profiles))
		for idx, p := range s.cfg.Profiles {
			existingIDs[p.ID] = idx
		}
		for _, p := range valid {
			if idx, ok := existingIDs[p.ID]; ok {
				s.cfg.Profiles[idx] = p
			} else {
				s.cfg.Profiles = append(s.cfg.Profiles, p)
			}
		}
	}

	return len(valid), s.saveLocked()
}

// NormalizeSubnetMask converts CIDR ("/24" or "24") or empty string into dotted decimal ("255.255.255.0").
func NormalizeSubnetMask(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultSubnetMask
	}
	trimmed := strings.TrimPrefix(raw, "/")
	if bits, err := strconv.Atoi(trimmed); err == nil && bits >= 1 && bits <= 32 {
		mask := net.CIDRMask(bits, 32)
		return fmt.Sprintf("%d.%d.%d.%d", mask[0], mask[1], mask[2], mask[3])
	}
	return raw
}

// MaskToPrefixLength converts "255.255.255.0" to 24 (or 0 if invalid).
func MaskToPrefixLength(maskStr string) int {
	ip := net.ParseIP(strings.TrimSpace(maskStr)).To4()
	if ip == nil {
		return 0
	}
	ones, bits := net.IPv4Mask(ip[0], ip[1], ip[2], ip[3]).Size()
	if bits != 32 || ones == 0 {
		return 0
	}
	return ones
}

func NormalizeProfile(p *Profile) {
	if p.ID == "" {
		p.ID = NewID()
	}
	p.Name = strings.TrimSpace(p.Name)
	p.AdapterName = strings.TrimSpace(p.AdapterName)
	p.AdapterDesc = strings.TrimSpace(p.AdapterDesc)
	p.Mode = strings.ToLower(strings.TrimSpace(p.Mode))
	if p.Mode != "static" && p.Mode != "alias" && p.Mode != "dhcp" {
		p.Mode = "static"
	}
	if p.Color == "" {
		p.Color = "#38BDF8"
	}
	p.IPAddress = strings.TrimSpace(p.IPAddress)
	p.Gateway = strings.TrimSpace(p.Gateway)
	p.DNS1 = strings.TrimSpace(p.DNS1)
	p.DNS2 = strings.TrimSpace(p.DNS2)

	if p.Mode == "static" || p.Mode == "alias" {
		p.SubnetMask = NormalizeSubnetMask(p.SubnetMask)
	}

	cleanExtras := make([]IPAlias, 0, len(p.ExtraIPs))
	for _, ex := range p.ExtraIPs {
		ex.IPAddress = strings.TrimSpace(ex.IPAddress)
		if ex.IPAddress == "" {
			continue
		}
		ex.SubnetMask = NormalizeSubnetMask(ex.SubnetMask)
		cleanExtras = append(cleanExtras, ex)
	}
	p.ExtraIPs = cleanExtras
}

func isValidIPv4(s string) bool {
	ip := net.ParseIP(strings.TrimSpace(s))
	return ip != nil && ip.To4() != nil
}

func isValidMask(s string) bool {
	return MaskToPrefixLength(s) > 0
}

func ValidateProfile(p Profile) error {
	if p.Name == "" {
		return errors.New("bitte einen Profilnamen eingeben")
	}
	if p.AdapterName == "" {
		return errors.New("bitte eine Netzwerkkarte auswählen")
	}
	if p.Mode == "dhcp" {
		return nil
	}
	if !isValidIPv4(p.IPAddress) {
		return fmt.Errorf("ungültige IPv4-Adresse: %q", p.IPAddress)
	}
	if !isValidMask(p.SubnetMask) {
		return fmt.Errorf("ungültige Subnetzmaske: %q", p.SubnetMask)
	}
	if p.Gateway != "" && !isValidIPv4(p.Gateway) {
		return fmt.Errorf("ungültiges Standard-Gateway: %q", p.Gateway)
	}
	if !p.DNSAuto {
		if p.DNS1 != "" && !isValidIPv4(p.DNS1) {
			return fmt.Errorf("ungültiger primärer DNS-Server: %q", p.DNS1)
		}
		if p.DNS2 != "" && !isValidIPv4(p.DNS2) {
			return fmt.Errorf("ungültiger sekundärer DNS-Server: %q", p.DNS2)
		}
	}
	for _, ex := range p.ExtraIPs {
		if !isValidIPv4(ex.IPAddress) {
			return fmt.Errorf("ungültige Zusatz-IP: %q", ex.IPAddress)
		}
		if !isValidMask(ex.SubnetMask) {
			return fmt.Errorf("ungültige Subnetzmaske für Zusatz-IP %s: %q", ex.IPAddress, ex.SubnetMask)
		}
	}
	return nil
}
