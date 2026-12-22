package exitpolicy

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type locationTransport func(*http.Request) (*http.Response, error)

func (f locationTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const validLocationJSON = `{"ip":"8.8.8.8","country":"US","country_name":"United States","country_code":"US","timezone":"America/Los_Angeles"}`

func TestLocationTimeouts(t *testing.T) {
	for _, tc := range []struct {
		name        string
		deadline    time.Duration
		before      time.Duration
		lastWorks   bool
		wantElapsed time.Duration
		wantCalls   int
		wantError   error
	}{
		{name: "last provider succeeds after four timeouts", lastWorks: true, wantElapsed: 39 * time.Second, wantCalls: 5},
		{name: "all providers time out", wantElapsed: 40 * time.Second, wantCalls: 5},
		{name: "caller deadline stops further providers", deadline: 20 * time.Second, wantElapsed: 20 * time.Second, wantCalls: 3, wantError: context.DeadlineExceeded},
		// A monitoring round also spends its 45-second budget on exit sampling
		// and environment checks; the last provider cannot extend that deadline.
		{name: "spent monitoring budget interrupts available last provider", deadline: 45 * time.Second, before: 9 * time.Second, lastWorks: true, wantElapsed: 45 * time.Second, wantCalls: 5, wantError: context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				started := time.Now()
				ctx := context.Background()
				if tc.deadline != 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, tc.deadline)
					defer cancel()
				}
				time.Sleep(tc.before)
				var hosts []string
				client := &http.Client{Timeout: 8 * time.Second, Transport: locationTransport(func(r *http.Request) (*http.Response, error) {
					hosts = append(hosts, r.URL.Host)
					if tc.lastWorks && r.URL.Host == "ipapi.co" {
						select {
						case <-time.After(7 * time.Second):
							return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(validLocationJSON))}, nil
						case <-r.Context().Done():
							return nil, r.Context().Err()
						}
					}
					<-r.Context().Done()
					return nil, r.Context().Err()
				})}
				loc, err := Lookup(ctx, client, net.ParseIP("8.8.8.8"), true)
				wantHosts := []string{"ipwho.is", "api.ip.sb", "ipwhois.app", "get.geojs.io", "ipapi.co"}
				if !slices.Equal(hosts, wantHosts[:tc.wantCalls]) {
					t.Fatalf("unexpected fallback requests: %v", hosts)
				}
				if elapsed := time.Since(started); elapsed != tc.wantElapsed {
					t.Fatalf("lookup used %v, want %v", elapsed, tc.wantElapsed)
				}
				switch {
				case tc.wantError != nil:
					if !errors.Is(err, tc.wantError) || loc != (Location{}) {
						t.Fatalf("caller deadline returned location=%+v, error=%v", loc, err)
					}
				case tc.lastWorks:
					if err != nil || loc.IP != "8.8.8.8" || loc.CountryCode != "US" || loc.Timezone != "America/Los_Angeles" {
						t.Fatalf("last provider did not recover the lookup: %+v, %v", loc, err)
					}
				default:
					if err == nil || loc != (Location{}) {
						t.Fatalf("timed-out providers returned location=%+v, error=%v", loc, err)
					}
					for _, host := range []string{"ipwho.is", "IP.SB", "ipwhois.app", "GeoJS", "ipapi.co"} {
						if !strings.Contains(err.Error(), host+"：连接失败或超时") {
							t.Fatalf("missing sanitized timeout for %s: %v", host, err)
						}
					}
				}
			})
		})
	}
}

func TestLocationRequestsDoNotSendProjectIdentity(t *testing.T) {
	requests := make(chan *http.Request, 5)
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Clone(context.Background())
		if r.Host != "ipapi.co" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, validLocationJSON)
	}))
	defer upstream.Close()
	endpoint, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := upstream.Client().Transport
	client := &http.Client{Transport: locationTransport(func(r *http.Request) (*http.Response, error) {
		forward := r.Clone(r.Context())
		forward.Host = r.URL.Host
		forward.URL.Scheme, forward.URL.Host = endpoint.Scheme, endpoint.Host
		return transport.RoundTrip(forward)
	})}
	if _, err := Lookup(context.Background(), client, net.ParseIP("8.8.8.8"), true); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"ipwho.is/8.8.8.8?fields=success,ip,country,country_code,region,region_code,city,timezone.id",
		"api.ip.sb/geoip/8.8.8.8",
		"ipwhois.app/json/8.8.8.8",
		"get.geojs.io/v1/ip/geo/8.8.8.8.json",
		"ipapi.co/8.8.8.8/json/",
	} {
		select {
		case r := <-requests:
			if got := r.Host + r.URL.RequestURI(); got != want || r.Method != http.MethodGet {
				t.Fatalf("unexpected provider request: %s %s", r.Method, got)
			}
			if r.UserAgent() != "Go-http-client/1.1" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Proxy-Authorization") != "" {
				t.Fatalf("provider received project identity or credentials: %v", r.Header)
			}
		default:
			t.Fatal("provider did not receive request", want)
		}
	}
}

// An exit that blocks every IP lookup site still gets its country and timezone
// from Cloudflare, right after the first provider.
func TestLocationCloudflareFallback(t *testing.T) {
	answer := func(ip, country, timezone string) http.Header {
		h := http.Header{}
		h.Set("cf-meta-ip", ip)
		h.Set("country", country)
		h.Set("city", "Mountain View")
		h.Set("timezone", timezone)
		return h
	}
	for _, tc := range []struct {
		name       string
		header     http.Header
		needRegion bool
		wantHosts  []string
		want       Location
	}{
		{name: "lookup sites blocked", header: answer("8.8.8.8", "US", "America/Los_Angeles"),
			wantHosts: []string{"ipwho.is", "speed.cloudflare.com"},
			want:      Location{IP: "8.8.8.8", Country: "US", CountryCode: "US", City: "Mountain View", Timezone: "America/Los_Angeles"}},
		{name: "prefixed names", header: http.Header{"Cf-Meta-Ip": {"8.8.8.8"}, "Cf-Meta-Country": {"US"}, "Cf-Meta-Timezone": {"America/Los_Angeles"}},
			wantHosts: []string{"ipwho.is", "speed.cloudflare.com"},
			want:      Location{IP: "8.8.8.8", Country: "US", CountryCode: "US", Timezone: "America/Los_Angeles"}},
		{name: "rule needs a region", header: answer("8.8.8.8", "US", "America/Los_Angeles"), needRegion: true,
			wantHosts: []string{"ipwho.is", "api.ip.sb", "ipwhois.app", "get.geojs.io", "ipapi.co"}},
		{name: "another exit address", header: answer("9.9.9.9", "US", "America/Los_Angeles")},
		{name: "no headers", header: http.Header{}},
		{name: "unknown country", header: answer("8.8.8.8", "XX", "America/Los_Angeles")},
		{name: "Tor", header: answer("8.8.8.8", "T1", "America/Los_Angeles")},
		{name: "no timezone", header: answer("8.8.8.8", "US", "")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hosts []string
			client := &http.Client{Transport: locationTransport(func(r *http.Request) (*http.Response, error) {
				hosts = append(hosts, r.URL.Host)
				if r.URL.Host != "speed.cloudflare.com" {
					return nil, errors.New("blocked by the exit")
				}
				if r.URL.String() != "https://speed.cloudflare.com/__down?bytes=0" || r.Method != http.MethodGet {
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Header: tc.header, Body: http.NoBody}, nil
			})}
			loc, err := Lookup(context.Background(), client, net.ParseIP("8.8.8.8"), tc.needRegion)
			loc.CheckedAt = time.Time{}
			if loc != tc.want || (err == nil) != (tc.want != Location{}) {
				t.Fatalf("location=%+v error=%v", loc, err)
			}
			wantHosts := tc.wantHosts
			if wantHosts == nil {
				wantHosts = []string{"ipwho.is", "speed.cloudflare.com", "api.ip.sb", "ipwhois.app", "get.geojs.io", "ipapi.co"}
			}
			if !slices.Equal(hosts, wantHosts) {
				t.Fatalf("requests went to %v, want %v", hosts, wantHosts)
			}
		})
	}
}

func TestPolicyNeedsRegion(t *testing.T) {
	for policy, want := range map[Policy]bool{
		{}: false, {Scope: "any"}: false, {Scope: "country"}: false, {Scope: "region"}: true, {Scope: "city"}: true,
		{Mode: "static", Scope: "city"}: false,
	} {
		if policy.NeedsRegion() != want {
			t.Errorf("%+v needs a region: %v, want %v", policy, !want, want)
		}
	}
}
