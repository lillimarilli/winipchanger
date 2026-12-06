package network

import (
	"testing"
	"winipchanger/internal/config"
)

func TestListAdaptersAndPingLoopback(t *testing.T) {
	adapters, err := ListAdapters()
	if err != nil {
		t.Fatalf("ListAdapters failed: %v", err)
	}
	if len(adapters) == 0 {
		t.Log("no Ethernet/Wi-Fi adapters returned")
	} else {
		for _, a := range adapters {
			t.Logf("Adapter: %s | Connected=%v | PrimaryIP=%s/%s | GW=%s | IPs=%d",
				a.Name, a.Connected, a.PrimaryIP, a.PrimaryMask, a.Gateway, len(a.IPs))
			if a.PrimaryMask == "" {
				t.Fatalf("expected PrimaryMask to be prefilled, got empty on %s", a.Name)
			}
		}
	}

	rtt, ok := PingIPv4("127.0.0.1", 500)
	if !ok || rtt < 0 {
		t.Fatalf("expected 127.0.0.1 ping ok, got ok=%v rtt=%d", ok, rtt)
	}

	// Verify multi-IP static active matching regardless of IP order
	mockAdapters := []AdapterInfo{
		{
			Name:        "Ethernet",
			Connected:   true,
			DHCPEnabled: false,
			PrimaryIP:   "192.168.10.131",
			IPs: []IPv4Entry{
				{IP: "192.168.0.131", SubnetMask: "255.255.255.0", PrefixLen: 24},
				{IP: "192.168.10.131", SubnetMask: "255.255.255.0", PrefixLen: 24},
			},
		},
	}
	prof := config.Profile{
		Name:        "Multi",
		AdapterName: "Ethernet",
		Mode:        "static",
		IPAddress:   "192.168.10.131",
		SubnetMask:  "255.255.255.0",
		ExtraIPs: []config.IPAlias{
			{IPAddress: "192.168.0.131", SubnetMask: "255.255.255.0"},
		},
	}
	if !IsProfileActive(mockAdapters, prof) {
		t.Fatalf("expected multi-IP profile to be detected as active")
	}
}
