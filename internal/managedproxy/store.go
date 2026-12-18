// Package managedproxy owns Cage's private proxy sources and generated core configuration.
package managedproxy

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/sylvinus/agent-vm/internal/exitpolicy"
	"github.com/sylvinus/agent-vm/internal/host"
	"go.yaml.in/yaml/v3"
)

const Group = "CAGE"
const ModeAuto = "auto"
const AllSources = "all"
const DelayURL = "https://www.gstatic.com/generate_204"
const MaxImport = 8 << 20
const maxStoreSize = 32 << 20

type Node struct {
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	Type   string         `json:"type"`
	Config map[string]any `json:"config"`
}
type Source struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	URL       string      `json:"url,omitempty"`
	Interval  int         `json:"interval_hours"`
	Updated   time.Time   `json:"updated_at"`
	Attempted time.Time   `json:"attempted_at"`
	Error     string      `json:"error,omitempty"`
	Usage     string      `json:"usage,omitempty"`
	Nodes     []Node      `json:"nodes"`
	Skipped   []NodeIssue `json:"skipped,omitempty"`
}
type Store struct {
	Version      int                          `json:"version"`
	Port         int                          `json:"port"`
	Auth         string                       `json:"auth"`
	Revision     string                       `json:"revision"`
	Mode         string                       `json:"mode,omitempty"`
	AutoSource   string                       `json:"auto_source,omitempty"`
	Selected     string                       `json:"selected"`
	RouteHops    []RouteHop                   `json:"route_hops,omitempty"`
	Chain        []string                     `json:"chain,omitempty"`
	Sources      []Source                     `json:"sources"`
	ExitPolicies map[string]exitpolicy.Policy `json:"exit_policies,omitempty"`
}

func Token() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func Dir(profile string) string { return filepath.Join(profile, "proxy") }
func Socket(profile string) string {
	h := sha256.Sum256([]byte(filepath.Clean(profile)))
	if runtime.GOOS == "windows" {
		return filepath.Join(os.TempDir(), fmt.Sprintf("cage-proxy-%x", h[:8]), "control.sock")
	}
	return filepath.Join("/tmp", fmt.Sprintf("cage-proxy-%d-%x", os.Getuid(), h[:8]), "control.sock")
}
func Load(profile string) (Store, error) {
	var s Store
	f, err := os.Open(filepath.Join(Dir(profile), "sources.json"))
	if os.IsNotExist(err) {
		return Store{Version: 1, Port: 17896, Auth: Token(), Sources: []Source{}}, nil
	}
	if err != nil {
		return s, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxStoreSize+1))
	if err != nil {
		return s, err
	}
	if len(b) > maxStoreSize || json.Unmarshal(b, &s) != nil || s.Version != 1 || s.Port < 1024 || s.Port > 65535 || len(s.Auth) != 48 {
		return s, errors.New("Super Cage 代理配置无效，请恢复私有配置备份")
	}
	return s, nil
}
func Write(path string, data []byte) error {
	if err := host.EnsurePrivateDir(filepath.Dir(path)); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".proxy-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = host.ProtectFile(f.Name()); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
func (s Store) Save(profile string) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if len(b) > maxStoreSize {
		return errors.New("代理来源配置总大小超过 32 MiB，请减少来源或节点；原配置已保留")
	}
	return Write(filepath.Join(Dir(profile), "sources.json"), b)
}
func (s Store) Endpoint() string { return fmt.Sprintf("socks5://cage:%s@127.0.0.1:%d", s.Auth, s.Port) }
func (s Store) Find(id string) (Node, bool) {
	if id == "" {
		return Node{}, false
	}
	for _, src := range s.Sources {
		for _, n := range src.Nodes {
			if n.ID == id {
				return n, true
			}
		}
	}
	return Node{}, false
}
func (s Store) Count() int {
	n := 0
	for _, src := range s.Sources {
		n += len(src.Nodes)
	}
	return n
}
func (s Store) IsAuto() bool { return s.Mode == ModeAuto }

func (s Store) AutoSourceID() string {
	if !s.IsAuto() {
		return ""
	}
	if s.AutoSource == "" {
		return AllSources
	}
	return s.AutoSource
}

func (s Store) AutoSourceName() string {
	id := s.AutoSourceID()
	if id == "" {
		return ""
	}
	if id == AllSources {
		return "全部来源"
	}
	for _, src := range s.Sources {
		if src.ID == id {
			return src.Name
		}
	}
	return ""
}

func (s Store) autoSources() ([]Source, int, error) {
	id := s.AutoSourceID()
	switch id {
	case "":
		return nil, 0, errors.New("当前未使用整份最低延迟")
	case AllSources:
		count := s.Count()
		if count == 0 {
			return nil, 0, errors.New("没有可供优选的节点，请先导入来源")
		}
		return s.Sources, count, nil
	}
	for i, src := range s.Sources {
		if src.ID == id {
			if len(src.Nodes) == 0 {
				return nil, 0, errors.New("所选来源没有可供优选的节点")
			}
			return s.Sources[i : i+1], len(src.Nodes), nil
		}
	}
	return nil, 0, errors.New("所选代理来源已不存在，请重新选择")
}

func (s Store) AutoPoolCount() int {
	if !s.IsAuto() {
		return 0
	}
	_, n, _ := s.autoSources()
	return n
}

// AutoPool preserves import order and only includes nodes accepted by parseNodes.
func (s Store) AutoPool() ([]Node, error) {
	sources, count, err := s.autoSources()
	if err != nil {
		return nil, err
	}
	nodes := make([]Node, 0, count)
	for _, src := range sources {
		nodes = append(nodes, src.Nodes...)
	}
	return nodes, nil
}

func (s Store) SelectionKey() string {
	if s.IsAuto() {
		return "auto:" + s.AutoSourceID()
	}
	return s.Selected
}

func (s Store) HasSelection() bool {
	if s.IsAuto() {
		return s.AutoPoolCount() > 0
	}
	_, ok := s.Find(s.Selected)
	return ok
}

func (s Store) ValidateSelection() error {
	_, err := s.Route()
	return err
}

func (s *Store) Import(name, rawURL string, data []byte, id string, interval int, usage string) error {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return errors.New("请填写 1–100 字节的来源名称")
	}
	if interval < 0 || interval > 168 {
		return errors.New("更新间隔应为 0–168 小时，0 表示手动更新")
	}
	if id == "" {
		id = Token()[:16]
	}
	nodes, skipped, err := parseNodes(data, id)
	if err != nil {
		return err
	}
	src := Source{ID: id, Name: name, URL: rawURL, Interval: interval, Updated: time.Now(), Attempted: time.Now(), Nodes: nodes, Usage: usage, Skipped: skipped}
	for i := range s.Sources {
		if s.Sources[i].ID == id {
			if s.IsAuto() {
				s.Sources[i] = src
				return nil
			}
			if len(s.RouteHops) > 0 {
				return s.refreshHops(i, src)
			}
			// Refresh must retain every hop of the saved route, including legacy
			// node-level dialers. A partial import cannot shorten a working chain.
			route, routeErr := s.Route()
			if s.Selected != "" && routeErr != nil {
				return routeErr
			}
			available := make(map[string]bool, len(nodes))
			for _, n := range nodes {
				available[n.ID] = true
			}
			required := make(map[string]bool, len(route))
			for _, hop := range route {
				required[hop] = true
			}
			for _, old := range s.Sources[i].Nodes {
				if required[old.ID] && !available[old.ID] {
					reason := "节点未包含在更新中"
					for _, issue := range skipped {
						if issue.Name == old.Name {
							reason = issue.Reason
							break
						}
					}
					return fmt.Errorf("订阅更新移除或跳过了当前出口或中转节点 %q：%s；原配置已保留，请先应用其他节点再更新", old.Name, reason)
				}
			}
			s.Sources[i] = src
			return nil
		}
	}
	s.Sources = append(s.Sources, src)
	return nil
}

func unsafeOption(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		for k, v := range x {
			if unsafeField(k, v) {
				return true
			}
		}
	case map[any]any:
		// YAML maps with a non-string key can still contain core option keys.
		for k, v := range x {
			key, _ := k.(string)
			if unsafeField(key, v) {
				return true
			}
		}
	case []any:
		for _, v := range x {
			if unsafeOption(v) {
				return true
			}
		}
	}
	return false
}

func unsafeField(key string, value any) bool {
	key = optionKey(key)
	if strings.Contains(key, "path") && key != "path" {
		return true
	}
	switch key {
	case "ca", "certificate", "private-key", "interface-name", "routing-mark":
		return true
	}
	return unsafeOption(value)
}

// Route returns the actual hops from entry to exit. Explicit UI chains override
// dialers at runtime without modifying subscription nodes or their credentials.
func (s Store) Route() ([]string, error) {
	if s.IsAuto() {
		// Pool members are alternatives, never sequential hops.
		_, _, err := s.autoSources()
		return nil, err
	}
	if len(s.RouteHops) > 0 {
		hops, err := s.resolveHops()
		if err != nil {
			return nil, err
		}
		ids := make([]string, len(hops))
		for i, h := range hops {
			ids[i] = h.target()
		}
		return ids, nil
	}
	if _, ok := s.Find(s.Selected); !ok {
		return nil, errors.New("请先选择有效的最终出口")
	}
	if len(s.Chain) > 0 {
		if s.Chain[len(s.Chain)-1] != s.Selected {
			return nil, errors.New("代理链与最终出口不一致，请重新配置代理")
		}
		seen := map[string]bool{}
		for _, id := range s.Chain {
			if _, ok := s.Find(id); !ok {
				return nil, errors.New("代理链中的节点已被移除，请重新选择；原配置已保留")
			}
			if seen[id] {
				return nil, errors.New("代理链不能重复使用同一个节点")
			}
			seen[id] = true
		}
		return append([]string(nil), s.Chain...), nil
	}
	var reversed []string
	seen := map[string]bool{}
	for id := s.Selected; id != ""; {
		n, ok := s.Find(id)
		if !ok || seen[id] {
			return nil, errors.New("导入的代理链存在循环或缺失节点，请检查来源配置")
		}
		seen[id] = true
		reversed = append(reversed, id)
		id, _ = n.Config["dialer-proxy"].(string)
	}
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	return reversed, nil
}

func (s Store) Runtime(profile string) ([]byte, error) {
	groups := []any{map[string]any{"name": Group, "type": "select", "proxies": []string{s.Selected}}}
	dialers := map[string]string{}
	if s.IsAuto() {
		pool, err := s.AutoPool()
		if err != nil {
			return nil, err
		}
		ids := make([]string, len(pool))
		for i, n := range pool {
			ids[i] = n.ID
		}
		groups[0] = testingGroup(Group, RelayStrategyURLTest, ids)
	} else if len(s.RouteHops) > 0 {
		hops, err := s.resolveHops()
		if err != nil {
			return nil, err
		}
		upstream := ""
		for _, h := range hops {
			if h.Relay == nil {
				dialers[h.NodeID] = upstream
			} else {
				groups = append(groups, testingGroup(h.GroupName, h.Relay.Strategy, h.Candidates))
				for _, id := range h.Candidates {
					dialers[id] = upstream
				}
			}
			upstream = h.target()
		}
	} else {
		if err := s.ValidateSelection(); err != nil {
			return nil, err
		}
		for i, id := range s.Chain {
			dialers[id] = ""
			if i > 0 {
				dialers[id] = s.Chain[i-1]
			}
		}
	}
	proxies := make([]map[string]any, 0, s.Count())
	for _, src := range s.Sources {
		for _, n := range src.Nodes {
			config := make(map[string]any, len(n.Config))
			for key, value := range n.Config {
				config[key] = value
			}
			config["udp"] = false
			// Older stores may contain legacy headers accepted before normalization.
			if err := normalizeWebSocket(config); err != nil {
				return nil, fmt.Errorf("节点 %q：%w", n.Name, err)
			}
			if via, overridden := dialers[n.ID]; overridden {
				delete(config, "dialer-proxy")
				if via != "" {
					config["dialer-proxy"] = via
				}
			}
			proxies = append(proxies, config)
		}
	}
	// Infrastructure DNS bootstraps only the core's server domains. Guest DNS
	// remains behind Cage Egress, and there is no host-system resolver fallback.
	dns := map[string]any{"enable": true, "ipv6": false, "use-hosts": false, "use-system-hosts": false, "default-nameserver": BootstrapDNSURLs(), "proxy-server-nameserver": BootstrapDNSURLs(), "nameserver": []string{"https://1.1.1.1/dns-query#" + Group}}
	config := map[string]any{"mixed-port": s.Port, "bind-address": "127.0.0.1", "allow-lan": false, "authentication": []string{"cage:" + s.Auth}, "skip-auth-prefixes": []string{}, "mode": "rule", "ipv6": false, "log-level": "warning", "find-process-mode": "off", "external-controller-unix": Socket(profile), "tun": map[string]any{"enable": false}, "dns": dns, "geo-auto-update": false, "profile": map[string]any{"store-selected": false}, "proxies": proxies, "proxy-groups": groups, "rules": []string{"MATCH," + Group}}
	// Measure a request on the established connection rather than folding
	// protocol and TLS setup into the node's displayed HTTP latency.
	config["unified-delay"] = true
	return yaml.Marshal(config)
}
