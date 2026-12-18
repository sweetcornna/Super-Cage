package exitpolicy

import (
	_ "embed"
	"encoding/binary"
	"fmt"
	"net/netip"
	"sort"
	"strings"
)

// The list applies to observed EXIT addresses, never destination servers or
// proxy entry points. IPv6 business egress is separately denied by EgressGate.
//
//go:embed data/mainland-ipv4.txt
var mainlandIPv4 string

var mainlandPrefixes, mainlandListError = parseMainlandPrefixes(mainlandIPv4)

func parseMainlandPrefixes(data string) ([]netip.Prefix, error) {
	var prefixes []netip.Prefix
	for _, line := range strings.Fields(data) {
		prefix, err := netip.ParsePrefix(line)
		if err != nil || !prefix.Addr().Is4() || prefix.Bits() < 8 || prefix != prefix.Masked() {
			return nil, fmt.Errorf("invalid bundled mainland prefix %q", line)
		}
		prefixes = append(prefixes, prefix)
	}
	if len(prefixes) == 0 {
		return nil, fmt.Errorf("bundled mainland prefix list is empty")
	}
	return prefixes, nil
}

// Keep the original prefixes for source verification. Merge their inclusive
// endpoints once, including overlapping and adjacent ranges in arbitrary order.
type ipv4Range struct{ first, last uint32 }

var mainlandRanges = mergeIPv4(mainlandPrefixes)

func ipv4Number(ip netip.Addr) uint32 {
	b := ip.As4()
	return binary.BigEndian.Uint32(b[:])
}

func mergeIPv4(prefixes []netip.Prefix) []ipv4Range {
	ranges := make([]ipv4Range, len(prefixes))
	for i, p := range prefixes {
		start := ipv4Number(p.Addr())
		ranges[i] = ipv4Range{start, start | (^uint32(0) >> p.Bits())}
	}
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].first < ranges[j].first })
	out := ranges[:0]
	for _, r := range ranges {
		if n := len(out); n > 0 && uint64(out[n-1].last)+1 >= uint64(r.first) {
			out[n-1].last = max(out[n-1].last, r.last)
		} else {
			out = append(out, r)
		}
	}
	return out
}
func containsIPv4(ranges []ipv4Range, ip netip.Addr) bool {
	n := ipv4Number(ip)
	i := sort.Search(len(ranges), func(i int) bool { return ranges[i].last >= n })
	return i < len(ranges) && ranges[i].first <= n
}

// CheckExitCountry is mandatory independently of the user-selected IP rule.
// A mainland list match is enough to deny; absence from the list cannot prove
// a non-mainland exit and still requires matching country evidence.
func CheckExitCountry(ip string, location *Location) (State, string) {
	address, err := netip.ParseAddr(ip)
	if err != nil || !address.Is4() || !address.IsGlobalUnicast() || address.IsPrivate() {
		return Unknown, "尚未取得有效的检测出口"
	}
	if mainlandListError != nil {
		return Unknown, "大陆出口网段库不可用，外网保持关闭"
	}
	if containsIPv4(mainlandRanges, address) {
		return Failed, "检测出口命中中国大陆 IP 网段，Super Cage 禁止使用大陆出口，外网保持关闭"
	}
	if location == nil || location.IP != address.String() {
		return Unknown, "无法确认出口国家或地区，外网保持关闭"
	}
	country := strings.ToUpper(strings.TrimSpace(location.CountryCode))
	if !validCountryCode(country) || country == "ZZ" || country == "XX" {
		return Unknown, "无法确认出口国家或地区，外网保持关闭"
	}
	if country == "CN" {
		return Failed, "检测出口位于中国大陆，Super Cage 禁止使用大陆出口，外网保持关闭"
	}
	return Passed, "检测出口未命中大陆网段，国家或地区信息符合非大陆出口要求"
}
