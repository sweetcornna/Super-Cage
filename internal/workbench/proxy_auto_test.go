package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sylvinus/agent-vm/internal/cage"
	"github.com/sylvinus/agent-vm/internal/managedproxy"
)

func TestProxyAutoDesktopAndMobile(t *testing.T) {
	s := testServer(t)
	p, err := managedproxy.Load(s.profile)
	if err != nil {
		t.Fatal(err)
	}
	first := p.Selected
	data := `proxies: [{name: other, type: http, server: 127.0.0.1, port: 80, password: private-pass}]`
	if err := p.Import("second", "https://example.org/private", []byte(data), "second", 0, ""); err != nil {
		t.Fatal(err)
	}
	second := p.Sources[1].Nodes[0].ID
	if err := p.Save(s.profile); err != nil {
		t.Fatal(err)
	}

	oldValidate, oldStart, oldFetch := validateProxyCore, startProxyCore, fetchProxySource
	t.Cleanup(func() { validateProxyCore, startProxyCore, fetchProxySource = oldValidate, oldStart, oldFetch })
	validations := 0
	validateProxyCore = func(_ context.Context, profile string, p managedproxy.Store) error {
		validations++
		if p.IsAuto() && (p.Selected != "" || len(p.Chain)+len(p.RouteHops) > 0) {
			return errors.New("auto validation retained fixed nodes")
		}
		_, err := p.Runtime(profile)
		return err
	}
	starts := 0
	startProxyCore = func(context.Context, string, managedproxy.Store) error { starts++; return nil }
	fetchProxySource = func(context.Context, *http.Client, string) ([]byte, string, error) {
		return []byte(strings.Replace(data, "other", "renamed", 1)), "", nil
	}

	call := func(method, path, body string) map[string]any {
		t.Helper()
		w := request(s, method, "/api/"+path, s.origin, body, true)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), p.Auth) {
			t.Fatal("leaked credentials", path)
		}
		var v map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	mutate := func(path, body string) managedproxy.Store {
		t.Helper()
		call("POST", path, body)
		s.jobs.workers.Wait()
		if job := s.jobs.snapshot(); job.Error != "" || job.Running {
			t.Fatal(job.Error)
		}
		got, err := managedproxy.Load(s.profile)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	if err := s.changeProxy("auto", proxyInput{SourceID: "gone"}, nil); err == nil {
		t.Fatal("unknown source")
	}
	if w := request(s, "POST", "/api/mobile/environment/proxy/select", s.origin, `{"source_id":"all","node_id":"first"}`, true); w.Code != 400 {
		t.Fatal("ambiguous mobile selection")
	}
	got := mutate("proxy/auto", `{"source_id":"all"}`)
	if !got.IsAuto() || got.SelectionKey() != "auto:all" || got.Selected != "" {
		t.Fatal("auto not stored")
	}
	cfg, _ := loadConfig(s.configPath)
	cfg.ExitPolicy = cage.ExitPolicy{Mode: "static", Scope: "country", IP: "8.8.8.8"}
	if err := s.saveExitPolicyConfig(cfg); err != nil {
		t.Fatal(err)
	}
	view := call("GET", "proxy", "")
	if view["mode"] != "auto" || view["auto_pool_count"] != float64(2) || view["auto_source_name"] != "全部来源" || view["active"] != true || view["active_node"] != "" {
		t.Fatal(view)
	}
	socket := managedproxy.Socket(s.profile)
	if err := os.MkdirAll(filepath.Dir(socket), 0700); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	if err := managedproxy.Write(filepath.Join(managedproxy.Dir(s.profile), "config.yaml"), []byte("interface-name: test0\n")); err != nil {
		t.Fatal(err)
	}
	var retested atomic.Bool
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encode := json.NewEncoder(w).Encode
		switch r.URL.Path {
		case "/configs":
			encode(map[string]any{"mixed-port": p.Port, "unified-delay": true, "interface-name": "test0"})
		case "/version":
			encode(map[string]string{"version": "test"})
		case "/proxies/CAGE":
			id := first
			if retested.Load() {
				id = second
			}
			encode(map[string]any{"now": id, "type": "URLTest", "all": []string{second, first}})
		case "/group/CAGE/delay":
			if r.URL.Query().Get("url") != managedproxy.DelayURL || r.URL.Query().Get("timeout") != "5000" {
				t.Error("bad retest query")
			}
			retested.Store(true)
			encode(map[string]int{first: 110, second: 21})
		case "/proxies/" + second + "/delay":
			encode(map[string]int{"delay": 21})
		default:
			http.NotFound(w, r)
		}
	})}
	go srv.Serve(listener)
	t.Cleanup(func() { srv.Close(); os.Remove(filepath.Dir(socket)) })
	view = call("GET", "proxy", "")
	if view["state"] != "prepared" || view["active_node"] != first {
		t.Fatal(view)
	}
	result := call("POST", "proxy/retest", "{}")
	if len(result["delays"].(map[string]any)) != 2 || result["delay"] != float64(21) || result["active_node"] != second || result["active_node_name"] != "other" || starts != 1 {
		t.Fatal(result)
	}
	for _, body := range []string{"{}", `{"node_id":"CAGE"}`, `{"node_id":"` + second + `"}`} {
		if call("POST", "proxy/delay", body)["delay"] != float64(21) {
			t.Fatal("delay", body)
		}
	}
	for _, view := range []map[string]any{call("GET", "mobile/environment", "")["proxy"].(map[string]any), call("GET", "mobile/environment/proxy", "")} {
		if view["mode"] != "auto" || view["active_node"] != second || view["auto_source"] != "all" {
			t.Fatal(view)
		}
	}
	got = mutate("mobile/environment/proxy/select", `{"source_id":"second"}`)
	if got.SelectionKey() != "auto:second" || got.ExitPolicies["auto:all"].IP != "8.8.8.8" || got.ExitPolicies[got.SelectionKey()].IP != "" {
		t.Fatal("policies mixed", got.ExitPolicies)
	}
	before, previousValidations := got.Revision, validations
	got = mutate("proxy/refresh", `{"id":"second","host_download":true}`)
	if validations != previousValidations+1 {
		t.Fatal("refresh validated the same source more than once")
	}
	if got.Revision == before || got.Sources[1].Nodes[0].ID == second || !got.IsAuto() {
		t.Fatal("refresh failed")
	}
	got = mutate("mobile/environment/proxy/select", `{"node_id":"`+first+`"}`)
	if got.IsAuto() || got.AutoSource != "" || got.Selected != first {
		t.Fatal("legacy mobile select")
	}
	got = mutate("proxy/route", `{"hops":[{"relay":{"strategy":"url-test","source_id":"second"}},{"node_id":"`+first+`"}]}`)
	if len(got.RouteHops) != 2 || got.SelectionKey() != first {
		t.Fatal("structured route")
	}
	if err := s.changeProxy("delete", proxyInput{ID: "second"}, nil); err == nil {
		t.Fatal("deleted bound relay")
	}
	mutate("proxy/auto", `{"source_id":"second"}`)
	got = mutate("proxy/delete", `{"id":"second"}`)
	if got.IsAuto() || got.HasSelection() {
		t.Fatal("deleted source remained selected")
	}
	mutate("proxy/auto", `{"source_id":"all"}`)
	cfg, _ = loadConfig(s.configPath)
	if cfg.ExitPolicy.IP != "8.8.8.8" {
		t.Fatal("lost auto policy")
	}
	got = mutate("proxy/import", `{"name":"added","content":"proxies: [{name: added, type: http, server: 127.0.0.1, port: 80}]"}`)
	if got.AutoPoolCount() != 2 {
		t.Fatal("new source missing")
	}
	got = mutate("proxy/delete", `{"id":"source"}`)
	if !got.IsAuto() || got.AutoPoolCount() != 1 {
		t.Fatal("remaining pool lost")
	}
	got = mutate("proxy/delete", `{"id":"`+got.Sources[0].ID+`"}`)
	if got.IsAuto() || got.HasSelection() {
		t.Fatal("empty pool still active")
	}
}

func TestProxyAutoAcceptedByRuntimeAndMacOSNetworkCheck(t *testing.T) {
	s := testServer(t)
	oldValidate, oldStart, oldPhysical := validateProxyCore, startProxyCore, physicalProxyInterface
	t.Cleanup(func() { validateProxyCore, startProxyCore, physicalProxyInterface = oldValidate, oldStart, oldPhysical })

	sentinel := errors.New("reached-core-start")
	validateProxyCore = func(_ context.Context, profile string, p managedproxy.Store) error {
		_, err := p.Runtime(profile)
		return err
	}
	startProxyCore = func(context.Context, string, managedproxy.Store) error { return nil }
	physicalProxyInterface = func(context.Context) (string, error) { return "en0", nil }

	if err := s.changeProxy("auto", proxyInput{SourceID: managedproxy.AllSources}, nil); err != nil {
		t.Fatal(err)
	}
	got, err := managedproxy.Load(s.profile)
	if err != nil {
		t.Fatal(err)
	}
	if !got.IsAuto() || got.Selected != "" || !got.HasSelection() {
		t.Fatalf("unexpected store state: %+v", got)
	}

	// checkMacOSNetwork must pass the store selection gate and reach core startup
	// instead of rejecting auto mode because store.Selected is empty.
	startProxyCore = func(context.Context, string, managedproxy.Store) error { return sentinel }
	if err := s.checkMacOSNetwork(); !errors.Is(err, sentinel) {
		t.Fatalf("checkMacOSNetwork() = %v, want %v", err, sentinel)
	}

	// startEnvironment must likewise pass the managed-proxy selection gate and
	// reach proxy activation/physical interface check rather than rejecting auto mode.
	if err := os.MkdirAll(s.environmentDir(), 0700); err != nil {
		t.Fatal(err)
	}
	ifaceErr := errors.New("reached-physical-interface")
	physicalProxyInterface = func(context.Context) (string, error) { return "", ifaceErr }
	if err := s.startEnvironment(false); !errors.Is(err, ifaceErr) {
		t.Fatalf("startEnvironment() = %v, want %v", err, ifaceErr)
	}
}
