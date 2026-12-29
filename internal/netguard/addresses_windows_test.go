package netguard

import (
	"net"
	"net/netip"
	"testing"
)

func TestWindowsPublicDestinationAllocations(t *testing.T) {
	var policy Policy
	dst := netip.MustParseAddrPort("1.1.1.1:443")
	// 两次查询只需传出两个指针。为编译器差异留出余量，避免重新为每个接口构建地址对象。
	allocs := testing.AllocsPerRun(10, func() {
		if !policy.Allows("tcp", dst) {
			t.Fatal("public destination denied")
		}
	})
	if allocs > 8 {
		t.Fatalf("unexpected per-flow allocations: %.0f", allocs)
	}
}

func BenchmarkWindowsPublicDestination(b *testing.B) {
	var policy Policy
	dst := netip.MustParseAddrPort("1.1.1.1:443")
	for b.Loop() {
		if !policy.Allows("tcp", dst) {
			b.Fatal("public destination denied")
		}
	}
}

func TestWindowsHostAddressCoverage(t *testing.T) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	if len(addrs) == 0 {
		t.Fatal("missing host addresses")
	}
	anycast := false
	for _, addr := range addrs {
		var raw net.IP
		switch n := addr.(type) {
		case *net.IPNet:
			raw = n.IP
		case *net.IPAddr:
			anycast = true
			raw = n.IP
		default:
			t.Fatalf("unexpected address %T", addr)
		}
		ip, ok := netip.AddrFromSlice(raw)
		if !ok || offHost(ip.Unmap()) {
			t.Fatalf("host address not protected: %v", addr)
		}
	}
	dst := netip.MustParseAddr("1.1.1.1")
	if offHost(dst) != offHostFromAddrs(dst, addrs, nil) {
		t.Fatalf("unexpected public address decision (anycast=%t)", anycast)
	}
}
