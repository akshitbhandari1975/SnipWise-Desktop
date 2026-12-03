package nearby

import (
	"context"
	"net"
	"os"
	"testing"
	"time"
)

func TestDialRejectsNonLANAndAmbiguousAddresses(t *testing.T) {
	for _, address := range []string{"example.com:80", "127.0.0.1:1234", "8.8.8.8:443", "[::1]:80", "192.168.1.2:0", "192.168.1.2:65536", "192.168.1.2:80/path", "192.168.1.2"} {
		conn, err := (LAN{}).Dial(context.Background(), address)
		if err == nil {
			_ = conn.Close()
			t.Fatalf("accepted %q", address)
		}
	}
}
func TestPreferPhysicalNetwork(t *testing.T) {
	list := ordered(map[string]net.Interface{"10.0.0.1": {Name: "vEthernet (WSL)"}, "192.168.0.2": {Name: "Wi-Fi"}})
	if len(list) != 2 || list[0] != "192.168.0.2" {
		t.Fatal(list)
	}
}

// Opt in to probe real adapter/multicast behavior; ordinary tests stay offline
// and deterministic. This is a one-host probe, not a two-device acceptance test.
func TestLANDiscovery(t *testing.T) {
	if os.Getenv("SNIPWISE_TEST_LAN") != "1" {
		t.Skip("set SNIPWISE_TEST_LAN=1 to probe the actual LAN adapter")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	listener, address, err := (LAN{}).Listen(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	advertiseError := make(chan error, 1)
	go func() { advertiseError <- (LAN{}).Advertise(ctx, address) }()
	for attempt := 0; attempt < 3; attempt++ {
		peers, err := (LAN{}).Discover(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, peer := range peers {
			if peer.Address == address {
				return
			}
		}
		select {
		case err := <-advertiseError:
			t.Fatal("advertise:", err)
		default:
		}
	}
	t.Fatalf("local receiver %s not found through multicast", address)
}
