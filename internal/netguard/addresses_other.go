//go:build !windows

package netguard

import (
	"net"
	"net/netip"
)

func offHost(a netip.Addr) bool {
	addrs, err := net.InterfaceAddrs()
	return offHostFromAddrs(a, addrs, err)
}
