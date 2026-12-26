package netguard

import (
	"net/netip"
	"unsafe"

	"golang.org/x/sys/windows"
)

var getAnycastTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetAnycastIpAddressTable")

// 每次检查都读取当前地址表。net.InterfaceAddrs 调用 GetAdaptersAddresses，
// 会额外向 DNS 服务查询每张网卡的配置。
func offHost(a netip.Addr) bool {
	// 沿用原策略，发现任播地址（*net.IPAddr）时拒绝访问。
	// 只读取 MIB_ANYCASTIPADDRESS_TABLE 开头的 ULONG NumEntries。
	var count *uint32
	status, _, _ := getAnycastTable.Call(windows.AF_UNSPEC, uintptr(unsafe.Pointer(&count)))
	if status != 0 || count == nil {
		return false
	}
	empty := *count == 0
	windows.FreeMibTable(unsafe.Pointer(count))
	if !empty {
		return false
	}

	var table *windows.MibUnicastIpAddressTable
	if windows.GetUnicastIpAddressTable(windows.AF_UNSPEC, &table) != nil || table == nil {
		return false
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	if table.NumEntries == 0 {
		return false
	}
	rows := unsafe.Slice(&table.Table[0], table.NumEntries)
	for i := range rows {
		addr := &rows[i].Address
		var ip netip.Addr
		switch addr.Family {
		case windows.AF_INET:
			ip = netip.AddrFrom4((*windows.RawSockaddrInet4)(unsafe.Pointer(addr)).Addr)
		case windows.AF_INET6:
			ip = netip.AddrFrom16(addr.Addr).Unmap()
		default:
			return false
		}
		if ip == a {
			return false
		}
	}
	return true
}
