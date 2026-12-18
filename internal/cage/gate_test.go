package cage

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fixtureSafetyReport(g *EgressGate) SafetyReport {
	s := g.Status()
	r := SafetyReport{Policy: SafetyPolicyVersion, ID: "fixture-only", RunID: s.RunID, CheckID: s.CheckID, Configuration: s.Configuration, CreatedAt: time.Now()}
	for _, id := range []string{"egress_policy", "proxy_transport", "dns_transport", "guest_settings", "browser_settings", "filesystem_boundary", "management_boundary", "fail_closed", "udp_policy", "ipv6_policy", "exit_consistency"} {
		r.Checks = append(r.Checks, SafetyCheck{ID: id, Title: id, Critical: true, State: CheckPassed, Evidence: "synthetic unit-test evidence", CheckedAt: r.CreatedAt})
	}
	return r
}

func fixtureGate(t *testing.T) *EgressGate {
	t.Helper()
	cfg := DefaultConfig()
	cfg.ProxyURL = "http://127.0.0.1:9"
	g, err := NewEgressGate(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Close("test complete") })
	return g
}

func fixtureGrant(t *testing.T, g *EgressGate) SafetyReport {
	t.Helper()
	if err := g.BeginCheck(); err != nil {
		t.Fatal(err)
	}
	r := fixtureSafetyReport(g)
	if err := g.Grant(r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSafetyReportRequiresCompleteCurrentEvidence(t *testing.T) {
	g := fixtureGate(t)
	if err := g.BeginCheck(); err != nil {
		t.Fatal(err)
	}
	valid := fixtureSafetyReport(g)
	for name, change := range map[string]func(*SafetyReport){
		"empty":               func(r *SafetyReport) { r.Checks = nil },
		"dns missing":         func(r *SafetyReport) { r.Checks = append(r.Checks[:2], r.Checks[3:]...) },
		"failed":              func(r *SafetyReport) { r.Checks[0].State = CheckFailed },
		"unknown":             func(r *SafetyReport) { r.Checks[0].State = CheckUnknown },
		"downgraded critical": func(r *SafetyReport) { r.Checks[0].Critical = false },
		"missing evidence":    func(r *SafetyReport) { r.Checks[0].Evidence = "" },
		"duplicate":           func(r *SafetyReport) { r.Checks = append(r.Checks, r.Checks[0]) },
		"old VM":              func(r *SafetyReport) { r.RunID = "old-run" },
		"old country policy":  func(r *SafetyReport) { r.Policy = "cage-safety/2" },
		"other configuration": func(r *SafetyReport) { r.Configuration = "other" },
		"expired":             func(r *SafetyReport) { r.CreatedAt = time.Now().Add(-25 * time.Hour) },
	} {
		t.Run(name, func(t *testing.T) {
			r := valid
			r.Checks = append([]SafetyCheck(nil), valid.Checks...)
			change(&r)
			if r.Authorizes(valid.RunID, valid.Configuration, time.Now()) == nil {
				t.Fatal("invalid evidence authorized networking")
			}
		})
	}
	valid.Checks = append(valid.Checks, SafetyCheck{ID: "reputation", Critical: false, State: CheckFailed})
	if err := valid.Authorizes(valid.RunID, valid.Configuration, time.Now()); err != nil {
		t.Fatalf("advisory blocked networking: %v", err)
	}
}

func TestGateStartsClosedAndOldReportCannotReopen(t *testing.T) {
	g := fixtureGate(t)
	public := netip.MustParseAddrPort("8.8.8.8:443")
	if g.Allows("tcp", public) {
		t.Fatal("new VM started online")
	}
	if _, err := g.DialContext(context.Background(), "tcp", public.String()); err == nil {
		t.Fatal("direct dial bypassed closed gate")
	}
	r := fixtureGrant(t, g)
	if !g.Allows("tcp", public) {
		t.Fatal("valid report did not enable proxy TCP")
	}
	if g.Allows("udp", public) || g.Allows("tcp", netip.MustParseAddrPort("127.0.0.1:17777")) {
		t.Fatal("grant weakened isolation policy")
	}
	if g.Allows("tcp", netip.MustParseAddrPort("[2606:4700:4700::1111]:443")) {
		t.Fatal("IPv6 bypassed the measured IPv4 policy")
	}
	g.Close("failure")
	if g.Renew(r.ID) == nil || g.Grant(r) == nil {
		t.Fatal("revoked report reopened networking")
	}
	if err := g.BeginCheck(); err != nil {
		t.Fatal(err)
	}
	if g.Grant(r) == nil {
		t.Fatal("report from previous check session replayed")
	}
}

func TestRenewCannotOutliveItsReport(t *testing.T) {
	g := fixtureGate(t)
	r := fixtureGrant(t, g)
	expiry := time.Now().Add(time.Second)
	g.mu.Lock()
	g.state.Report.CreatedAt = expiry.Add(-SafetyReportLifetime)
	g.mu.Unlock()
	if err := g.Renew(r.ID); err != nil {
		t.Fatal(err)
	}
	if g.Status().Until.After(expiry) {
		t.Fatal("renewal exceeded report lifetime")
	}
}

func TestGateRevokesEstablishedTunnelAndLease(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != "8.8.8.8:443" {
			w.WriteHeader(400)
			return
		}
		conn, reader, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = reader.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
		_ = reader.Flush()
		_, _ = io.Copy(conn, reader)
	}))
	defer proxy.Close()
	cfg := DefaultConfig()
	cfg.ProxyURL = proxy.URL
	g, err := NewEgressGate(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close("test complete")
	fixtureGrant(t, g)
	conn, err := g.DialContext(context.Background(), "tcp", "8.8.8.8:443")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	_, _ = conn.Write([]byte("ping"))
	var b [4]byte
	if _, err = io.ReadFull(conn, b[:]); err != nil || string(b[:]) != "ping" {
		t.Fatal("proxy tunnel did not transport bytes", err)
	}
	g.mu.Lock()
	g.armLocked(20 * time.Millisecond)
	g.mu.Unlock()
	deadline := time.Now().Add(time.Second)
	for g.Status().Mode != GateClosed && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if _, err = conn.Write([]byte("must not send")); err == nil {
		t.Fatal("expired lease retained established connection")
	}
	if g.Status().Mode != GateClosed {
		t.Fatal("expired gate stayed open")
	}
}

func TestGateCancelsStalledProxyHandshake(t *testing.T) {
	entered := make(chan struct{})
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		close(entered)
		_, _ = io.Copy(io.Discard, conn)
	}))
	defer proxy.Close()
	cfg := DefaultConfig()
	cfg.ProxyURL = proxy.URL
	g, err := NewEgressGate(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close("test complete")
	fixtureGrant(t, g)
	done := make(chan error, 1)
	go func() {
		c, e := g.DialContext(context.Background(), "tcp", "8.8.8.8:443")
		if c != nil {
			c.Close()
		}
		done <- e
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("CONNECT did not reach fixture")
	}
	g.Close("revoke while dialing")
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("revoked dial succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("revoke did not interrupt CONNECT handshake")
	}
}

func TestDiagnosticServiceCannotForwardArbitraryInput(t *testing.T) {
	var requests atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1); w.WriteHeader(502) }))
	defer proxy.Close()
	cfg := DefaultConfig()
	cfg.ProxyURL = proxy.URL
	g, err := NewEgressGate(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close("test complete")
	if err = g.BeginCheck(); err != nil {
		t.Fatal(err)
	}
	for _, request := range []string{
		"CONNECT attacker.example:443 HTTP/1.1\r\nHost: 198.18.0.254\r\n\r\n",
		"GET /egress?secret=value HTTP/1.1\r\nHost: 198.18.0.254\r\n\r\n",
		"GET /egress HTTP/1.1\r\nHost: attacker.example\r\n\r\n",
	} {
		conn, err := g.DialContext(context.Background(), "tcp", DiagnosticAddress)
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.SetDeadline(time.Now().Add(time.Second))
		_, _ = io.WriteString(conn, request)
		resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
		conn.Close()
		if err != nil || resp.StatusCode != 400 {
			t.Fatal("unsafe probe input accepted", err)
		}
	}
	if requests.Load() != 0 {
		t.Fatal("untrusted request reached upstream")
	}
	if err = g.SetFault(true); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/egress", "/dns"} {
		conn, err := g.DialContext(context.Background(), "tcp", DiagnosticAddress)
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.SetDeadline(time.Now().Add(time.Second))
		_, _ = io.WriteString(conn, "GET "+path+" HTTP/1.1\r\nHost: 198.18.0.254\r\n\r\n")
		resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
		conn.Close()
		if err != nil || resp.StatusCode != 503 {
			t.Fatal("fault probe did not fail closed", err)
		}
	}
	if requests.Load() != 0 {
		t.Fatal("fault drill contacted upstream")
	}
	if s := g.Status(); s.Counters.FaultTCP != 1 || s.Counters.FaultDNS != 1 {
		t.Fatal("fault path was not exercised")
	}
}

func TestGateControlAuthenticationAndConfigInvalidation(t *testing.T) {
	dir := t.TempDir()
	cfg := DefaultConfig()
	cfg.ProxyURL = "http://127.0.0.1:9"
	path := filepath.Join(dir, "config.json")
	data, _ := json.Marshal(cfg)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	g, err := NewEgressGate(cfg)
	if err != nil {
		t.Fatal(err)
	}
	stop, err := StartGateControl(path, dir, g)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	client, err := OpenGateClient(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = client.Status(context.Background()); err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", client.record.Socket)
	}}
	defer transport.CloseIdleConnections()
	for _, name := range []string{"Origin", "Authorization"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://cage/status", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+client.record.Token)
		req.Header.Add(name, "")
		resp, err := transport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("accepted ambiguous %s", name)
		}
	}
	bad := *client
	bad.record.Token = strings.Repeat("0", 64)
	if _, err = bad.Status(context.Background()); err == nil {
		t.Fatal("unauthenticated control accepted")
	}
	fixtureGrant(t, g)
	longReason := strings.Repeat("故", 32<<10)
	if state, err := client.Close(context.Background(), longReason); err != nil || state.Mode != GateClosed || state.Reason != strings.Repeat("故", 66) {
		t.Fatalf("close with a long diagnostic: mode=%q reason=%q error=%v", state.Mode, state.Reason, err)
	}
	fixtureGrant(t, g)
	cfg.Timezone = "Europe/London"
	data, _ = json.Marshal(cfg)
	_ = os.WriteFile(path, data, 0600)
	deadline := time.Now().Add(2 * time.Second)
	for g.Status().Mode != GateClosed && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if g.Status().Mode != GateClosed {
		t.Fatal("changed configuration retained network authorization")
	}
}

func TestShortenedLeaseCannotExtendAuthorization(t *testing.T) {
	g := fixtureGate(t)
	r := fixtureGrant(t, g)
	g.ShortenLeaseForTest(2 * GateLease)
	if err := g.Renew(r.ID); err != nil {
		t.Fatal(err)
	}
	if limit := time.Now().Add(GateLease); g.Status().Until.After(limit) {
		t.Fatal("a longer lease was accepted")
	}
	g.ShortenLeaseForTest(30 * time.Millisecond)
	if err := g.Renew(r.ID); err != nil {
		t.Fatal(err)
	}
	if limit := time.Now().Add(30 * time.Millisecond); g.Status().Until.After(limit) {
		t.Fatal("shortened lease not applied")
	}
	deadline := time.Now().Add(2 * time.Second)
	for g.Status().Mode != GateClosed && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if state := g.Status(); state.Mode != GateClosed || state.Reason != "检查或监测授权已到期" {
		t.Fatalf("short lease did not close by its timer: %+v", state)
	}
}

func TestGateRejectsFaultGrantAndLateRead(t *testing.T) {
	g := fixtureGate(t)
	if err := g.BeginCheck(); err != nil {
		t.Fatal(err)
	}
	if err := g.SetFault(true); err != nil {
		t.Fatal(err)
	}
	if err := g.Grant(fixtureSafetyReport(g)); err == nil {
		t.Fatal("granted during outage drill")
	}
	fixtureGrant(t, g)
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	conn, err := g.track(&revokedReadConn{Conn: client, gate: g}, g.Status().Epoch)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := conn.Read(make([]byte, 1)); n != 0 || err != ErrGateClosed {
		t.Fatalf("read after revoke: %d, %v", n, err)
	}
}

type revokedReadConn struct {
	net.Conn
	gate *EgressGate
}

func (c *revokedReadConn) Read(p []byte) (int, error) {
	c.gate.Close("revoked during read")
	p[0] = 'x'
	return 1, nil
}

func TestLoadRejectsHiddenTrailingConfiguration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	data, _ := json.Marshal(DefaultConfig())
	data = append(data, strings.Repeat(" ", (64<<10)-len(data))+"{}"...)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("accepted a second configuration after the read limit")
	}
}

func TestGateCannotStartCheckAfterControllerStops(t *testing.T) {
	g := fixtureGate(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	g.Close("stopped")
	if err := g.beginCheck(ctx); err != context.Canceled || g.Status().Mode != GateClosed {
		t.Fatal("a pending check reopened the stopped controller", err)
	}
}

func TestGateClientRejectsConcatenatedStatus(t *testing.T) {
	dir, err := os.MkdirTemp(gateTempDir(), "gate-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encoder := json.NewEncoder(w)
		_ = encoder.Encode(GateStatus{RunID: "current", Policy: SafetyPolicyVersion})
		_ = encoder.Encode(GateStatus{RunID: "other", Policy: SafetyPolicyVersion})
	})}
	defer server.Close()
	go server.Serve(listener)
	client := GateClient{record: gateRecord{Socket: path, RunID: "current"}}
	if _, err := client.Status(t.Context()); err == nil || !strings.Contains(err.Error(), "当前运行实例") {
		t.Fatal("invalid status was not rejected", err)
	}
}
