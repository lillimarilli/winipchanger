package config

import (
	"path/filepath"
	"testing"
)

func TestSubnetMaskDefaultAndCIDR(t *testing.T) {
	if got := NormalizeSubnetMask(""); got != "255.255.255.0" {
		t.Fatalf("expected default 255.255.255.0, got %s", got)
	}
	if got := NormalizeSubnetMask("/24"); got != "255.255.255.0" {
		t.Fatalf("expected /24 -> 255.255.255.0, got %s", got)
	}
	if got := NormalizeSubnetMask("16"); got != "255.255.0.0" {
		t.Fatalf("expected 16 -> 255.255.0.0, got %s", got)
	}
	if pref := MaskToPrefixLength("255.255.254.0"); pref != 23 {
		t.Fatalf("expected prefix 23, got %d", pref)
	}
}

func TestProfileNormalizeAndExportImport(t *testing.T) {
	p := Profile{
		Name:        "Test Büro",
		AdapterName: "Ethernet",
		Mode:        "static",
		IPAddress:   "192.168.10.50",
		SubnetMask:  "", // empty -> must default to 255.255.255.0
		Gateway:     "192.168.10.254",
		DNS1:        "1.1.1.1",
		ExtraIPs: []IPAlias{
			{IPAddress: "192.168.0.50", SubnetMask: "/24"},
		},
	}
	NormalizeProfile(&p)
	if p.SubnetMask != DefaultSubnetMask {
		t.Fatalf("expected prefilled subnet %s, got %s", DefaultSubnetMask, p.SubnetMask)
	}
	if len(p.ExtraIPs) != 1 || p.ExtraIPs[0].SubnetMask != DefaultSubnetMask {
		t.Fatalf("expected normalized extra IP subnet, got %+v", p.ExtraIPs)
	}
	if err := ValidateProfile(p); err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}

	tmpDir := t.TempDir()
	store := &Store{
		path: filepath.Join(tmpDir, "config.json"),
		cfg:  DefaultConfig(),
	}
	saved, err := store.UpsertProfile(p)
	if err != nil {
		t.Fatalf("UpsertProfile failed: %v", err)
	}
	expFile := filepath.Join(tmpDir, "export.json")
	if err := store.ExportToFile(expFile); err != nil {
		t.Fatalf("ExportToFile failed: %v", err)
	}

	store2 := &Store{
		path: filepath.Join(tmpDir, "config2.json"),
		cfg:  DefaultConfig(),
	}
	count, err := store2.ImportFromFile(expFile, true)
	if err != nil || count != 1 {
		t.Fatalf("ImportFromFile failed: count=%d err=%v", count, err)
	}
	got, ok := store2.GetProfile(saved.ID)
	if !ok || got.Name != "Test Büro" {
		t.Fatalf("imported profile mismatch: %+v", got)
	}
}
