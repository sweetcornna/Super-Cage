package managedproxy

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"go.yaml.in/yaml/v3"
)

func autoStore(t *testing.T) (string, Store) {
	t.Helper()
	profile := t.TempDir()
	p, err := Load(profile)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		if err := p.Import("Sub "+id, "", []byte(testNodes), id, 0, ""); err != nil {
			t.Fatal(err)
		}
	}
	p.Revision = "v1"
	p.Mode, p.AutoSource = ModeAuto, "a"
	return profile, p
}

func TestAutoProxyStoreRuntimeAndRefresh(t *testing.T) {
	profile, p := autoStore(t)
	for _, id := range []string{"a", "", "all"} {
		p.AutoSource = id
		want := 2
		key, name := "auto:a", "Sub a"
		if id != "a" {
			want, key, name = 4, "auto:all", "全部来源"
		}
		pool, err := p.AutoPool()
		if err != nil || len(pool) != want || !p.HasSelection() || p.SelectionKey() != key || p.AutoSourceName() != name {
			t.Fatal("bad selection", id, err)
		}
		if route, err := p.Route(); err != nil || len(route) != 0 {
			t.Fatal("pool became chain", route, err)
		}
		if err := p.Save(profile); err != nil {
			t.Fatal(err)
		}
		loaded, err := Applied(profile, p.Endpoint(), p.Revision)
		if err != nil || loaded.Version != 1 || !loaded.IsAuto() || loaded.Selected != "" {
			t.Fatal("auto not applied", err)
		}
		data, err := loaded.Runtime(profile)
		if err != nil {
			t.Fatal(err)
		}
		var cfg map[string]any
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			t.Fatal(err)
		}
		proxies := cfg["proxies"].([]any)
		groups := cfg["proxy-groups"].([]any)
		ids := make([]any, len(pool))
		for i, n := range pool {
			ids[i] = n.ID
		}
		expected := map[string]any{"name": "CAGE", "type": "url-test", "proxies": ids, "url": DelayURL, "interval": 300, "tolerance": 50, "lazy": false}
		if len(groups) != 1 || !reflect.DeepEqual(groups[0], expected) || len(proxies) != 4 || cfg["unified-delay"] != true || cfg["ipv6"] != false || cfg["allow-lan"] != false || cfg["bind-address"] != "127.0.0.1" || cfg["rules"].([]any)[0] != "MATCH,CAGE" || cfg["authentication"].([]any)[0] != "cage:"+p.Auth {
			t.Fatal("incorrect group or hardening", groups)
		}
		for i, v := range proxies {
			n := v.(map[string]any)
			if n["udp"] != false || i%2 == 1 && n["dialer-proxy"] != p.Sources[i/2].Nodes[0].ID {
				t.Fatal("proxy changed", i)
			}
		}
	}
	p.AutoSource = "absent"
	if p.HasSelection() || p.ValidateSelection() == nil {
		t.Fatal("missing source accepted")
	}
	p.AutoSource = "a"
	p.Selected = p.Sources[0].Nodes[0].ID
	if err := p.Import("Sub a", "", []byte(`proxies: [{name: new, type: socks5, server: 127.0.0.1, port: 1080}]`), "a", 0, ""); err != nil || p.AutoPoolCount() != 1 {
		t.Fatal("refresh rejected", err)
	}
	p.Sources[0].Nodes = nil
	if p.HasSelection() || p.ValidateSelection() == nil {
		t.Fatal("empty source accepted")
	}
	p.Mode, p.AutoSource, p.Selected = "", "", p.Sources[1].Nodes[0].ID
	if err := p.Save(profile); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(Dir(profile), "sources.json"))
	if err != nil || strings.Contains(string(b), `"mode"`) || strings.Contains(string(b), "auto_source") {
		t.Fatal("legacy fields changed", err)
	}
	legacy, err := Applied(profile, p.Endpoint(), p.Revision)
	if err != nil || legacy.SelectionKey() != p.Selected || legacy.IsAuto() {
		t.Fatal("legacy selection", err)
	}
}

func TestAutoProxyReadinessAndConnectionReuse(t *testing.T) {
	profile, p := autoStore(t)
	a, b := p.Sources[0].Nodes[0].ID, p.Sources[0].Nodes[1].ID
	var response atomic.Value
	serve := func(profile string) *atomic.Int32 {
		t.Helper()
		if err := Write(filepath.Join(Dir(profile), "config.yaml"), []byte("interface-name: test0")); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Dir(Socket(profile))
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		listener, err := net.Listen("unix", Socket(profile))
		if err != nil {
			t.Fatal(err)
		}
		count := new(atomic.Int32)
		srv := &http.Server{ConnState: func(_ net.Conn, state http.ConnState) {
			if state == http.StateNew {
				count.Add(1)
			}
		}, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/configs" {
				json.NewEncoder(w).Encode(map[string]any{"mixed-port": p.Port, "interface-name": "test0", "unified-delay": true})
				return
			}
			json.NewEncoder(w).Encode(response.Load())
		})}
		go srv.Serve(listener)
		t.Cleanup(func() { srv.Close(); os.Remove(dir) })
		return count
	}
	other := t.TempDir()
	first, second := serve(profile), serve(other)
	ctx := context.Background()
	for i, group := range []coreGroup{
		{a, "urltest", []string{b, a}}, {b, "Selector", []string{a, b}}, {a, "URLTest", []string{a}}, {a, "URLTest", []string{a, a}}, {"", "URLTest", []string{a, b}}, {"other", "URLTest", []string{a, b}}, {b, "URLTest", []string{a, b, "extra"}},
	} {
		response.Store(group)
		if Running(ctx, profile, p) != (i == 0) {
			t.Fatal("wrong readiness", i)
		}
	}
	response.Store(coreGroup{b, "URLTest", []string{a, b}})
	if !Running(ctx, other, p) || first.Load() != 1 || second.Load() != 1 {
		t.Fatal("socket not reused or mixed profiles", first.Load(), second.Load())
	}
}

func TestProxyRelayRefreshAndDialers(t *testing.T) {
	profile, p := autoStore(t)
	a, b := p.Sources[0].Nodes[0].ID, p.Sources[0].Nodes[1].ID
	exit := p.Sources[1].Nodes[0].ID
	hops := []RouteHop{{Relay: &RelayGroup{Strategy: "fallback", NodeIDs: []string{b, a}}}, {Relay: &RelayGroup{Strategy: "url-test", SourceID: "b"}}, {NodeID: exit}}
	if err := p.SetRouteHops(hops); err != nil || p.IsAuto() || p.SelectionKey() != exit {
		t.Fatal(err)
	}
	if err := p.SetRouteHops(hops[:2]); err == nil {
		t.Fatal("group as exit")
	}
	if err := p.SetRouteHops([]RouteHop{hops[0], {NodeID: a}, hops[2]}); err == nil {
		t.Fatal("repeated node")
	}
	data, err := p.Runtime(profile)
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Proxies []map[string]any
		Groups  []map[string]any `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Groups) != 3 || cfg.Groups[0]["type"] != "select" || cfg.Groups[1]["type"] != "fallback" || !reflect.DeepEqual(cfg.Groups[1]["proxies"], []any{b, a}) || cfg.Groups[2]["type"] != "url-test" || !reflect.DeepEqual(cfg.Groups[2]["proxies"], []any{p.Sources[1].Nodes[1].ID}) || cfg.Proxies[2]["dialer-proxy"] != "CAGE-RELAY-1" || cfg.Proxies[3]["dialer-proxy"] != "CAGE-RELAY-0" || cfg.Proxies[1]["dialer-proxy"] != nil {
		t.Fatal("broken relay chain", cfg.Groups)
	}
	if os.Getenv("CAGE_PROXY_INTEGRATION") == "1" {
		if err := Validate(context.Background(), profile, p); err != nil {
			t.Fatal(err)
		}
	}
	update := func(name string) error {
		return p.Import("a", "", []byte("proxies: [{name: "+name+", type: http, server: 127.0.0.1, port: 80}]"), "a", 0, "")
	}
	if err := update("edge"); err != nil {
		t.Fatal(err)
	}
	if err := update("gone"); err == nil || !reflect.DeepEqual(p.RouteHops[0].Relay.NodeIDs, []string{a}) {
		t.Fatal("lost working relay", err)
	}
}
