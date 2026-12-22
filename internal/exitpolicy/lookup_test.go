package exitpolicy

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
)

func TestMainlandIntervalBoundariesAndAnchors(t *testing.T) {
	prefixes, err := parseMainlandPrefixes("255.255.255.255/32 1.2.4.0/24 1.2.3.128/25 1.2.3.0/24 1.2.7.0/24")
	if err != nil {
		t.Fatal(err)
	}
	ranges := mergeIPv4(prefixes)
	if len(ranges) != 3 {
		t.Fatal(ranges)
	}
	for ip, want := range map[string]bool{"1.2.2.255": false, "1.2.3.0": true, "1.2.4.255": true, "1.2.5.0": false, "1.2.7.1": true, "255.255.255.255": true} {
		if containsIPv4(ranges, netip.MustParseAddr(ip)) != want {
			t.Fatal(ip)
		}
	}
	for _, p := range mainlandPrefixes {
		if !containsIPv4(mainlandRanges, p.Addr()) {
			t.Fatal("lost prefix", p)
		}
	}
	for code, want := range map[string]bool{"us": true, "USA": false, "A0": false, "🇺🇸": false, "AZ": true, "": true} {
		if ((Policy{CountryCode: code}).Validate() == nil) != want {
			t.Fatal(code)
		}
	}
	policy := Policy{Mode: "dynamic", Scope: "city", CountryCode: "US", Region: "California"}
	if policy.BindMissing(Location{IP: "8.8.8.8", CountryCode: "US", Region: "Nevada", City: "Reno"}).City != "" {
		t.Fatal("bound city outside region")
	}
}

func TestLocationFallbackStaysOnHTTPSAndRejectsUnknownEvidence(t *testing.T) {
	count := 0
	client := &http.Client{Transport: locationTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" {
			t.Fatal("insecure redirect")
		}
		count++
		code, body, header := 200, validLocationJSON, http.Header{}
		switch count {
		case 1:
			code = 302
			header.Set("Location", "http://unknown.invalid/")
		case 2:
			body = strings.ReplaceAll(body, `"US"`, `"ZZ"`)
		case 3:
			body = `{"success":true,"country_code":"US","ip":"1.1.1.1","timezone":"UTC"}`
		}
		return &http.Response{StatusCode: code, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	loc, err := Lookup(context.Background(), client, net.ParseIP("8.8.8.8"), true)
	if err != nil || count != 4 || loc.CountryCode != "US" {
		t.Fatal(err, count, loc)
	}
}
