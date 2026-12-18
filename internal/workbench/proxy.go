package workbench

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sylvinus/agent-vm/internal/cage"
	"github.com/sylvinus/agent-vm/internal/managedproxy"
)

var (
	validateProxyCore = managedproxy.Validate
	startProxyCore    = managedproxy.Start
	fetchProxySource  = managedproxy.Fetch
)

type proxyInput struct {
	ID           string                  `json:"id"`
	Name         string                  `json:"name"`
	URL          string                  `json:"url"`
	Content      string                  `json:"content"`
	Interval     int                     `json:"interval_hours"`
	HostDownload bool                    `json:"host_download"`
	SourceID     string                  `json:"source_id"`
	Hops         []managedproxy.RouteHop `json:"hops"`
	NodeID       string                  `json:"node_id"`
	NodeIDs      []string                `json:"node_ids"`
	Port         int                     `json:"port"`
	scheduled    bool
}

func (s *Server) proxyStatus(w http.ResponseWriter, r *http.Request) {
	p, err := managedproxy.Load(s.profile)
	if err != nil {
		requestError(w, err)
		return
	}
	cfg, err := loadConfig(s.configPath)
	if err != nil {
		requestError(w, err)
		return
	}
	sources := make([]any, 0, len(p.Sources))
	for _, src := range p.Sources {
		nodes := make([]any, 0, len(src.Nodes))
		for _, n := range src.Nodes {
			nodes = append(nodes, map[string]any{"id": n.ID, "name": n.Name, "type": n.Type})
		}
		host := ""
		if u, e := url.Parse(src.URL); e == nil {
			host = u.Hostname()
		}
		sources = append(sources, map[string]any{"id": src.ID, "name": src.Name, "remote": src.URL != "", "host": host, "interval_hours": src.Interval, "updated_at": src.Updated, "error": src.Error, "usage": src.Usage, "nodes": nodes, "skipped": src.Skipped})
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	snapshot := s.proxyState(ctx, p, cfg)
	var version struct {
		Version string `json:"version"`
	}
	if snapshot.running {
		_ = managedproxy.API(ctx, s.profile, "GET", "/version", nil, &version)
	}
	_, coreErr := managedproxy.CorePath()
	view := snapshot.view(p)
	view["sources"], view["port"] = sources, p.Port
	view["core_available"], view["version"] = coreErr == nil, version.Version
	view["bootstrap_dns"] = strings.Join(managedproxy.BootstrapDNSURLs(), "、")
	view["udp_blocked"], view["ipv6_blocked"] = true, true
	jsonReply(w, view)
}

type proxySnapshot struct {
	state, label    string
	running, active bool
	live            managedproxy.LiveSelection
}

func (snapshot proxySnapshot) view(p managedproxy.Store) map[string]any {
	route, err := p.Route()
	routeError := ""
	if err != nil && (p.IsAuto() || p.Selected != "") {
		routeError = err.Error()
	}
	if route == nil {
		route = append([]string{}, p.Chain...)
	}
	mode, id := "single", p.Selected
	if p.IsAuto() {
		mode, id = managedproxy.ModeAuto, snapshot.live.NodeID
	} else if len(route) > 1 || len(p.RouteHops) > 1 {
		mode = "chain"
	}
	node, _ := p.Find(id)
	selected, _ := p.Find(p.Selected)
	var hops any = p.RouteHops
	if snapshot.live.Hops != nil {
		hops = snapshot.live.Hops
	}
	return map[string]any{
		"route": route, "route_error": routeError, "route_hops": hops,
		"selected": p.Selected, "selected_name": selected.Name, "revision": p.Revision,
		"running": snapshot.running, "active": snapshot.active, "state": snapshot.state, "state_label": snapshot.label, "network_open": snapshot.state == "ready",
		"mode": mode, "auto_source": p.AutoSourceID(), "auto_source_name": p.AutoSourceName(), "auto_pool_count": p.AutoPoolCount(),
		"active_node": id, "active_node_name": node.Name,
	}
}

// proxyState is the user-facing state of the managed proxy, shared by the
// desktop proxy page and the phone's environment view.
func (s *Server) proxyState(ctx context.Context, p managedproxy.Store, cfg cage.Config) proxySnapshot {
	active := p.CheckApplied(cfg.ProxyURL, cfg.ProxyRevision) == nil
	live, err := managedproxy.RunningSelection(ctx, s.profile, p)
	running := err == nil
	state, label := "unconfigured", "尚未配置"
	if p.HasSelection() {
		state, label = "unapplied", "尚未应用"
	}
	if active {
		state, label = "stopped", "代理已停止"
		if running {
			state, label = "prepared", "待启动环境"
			if s.vmRunning() {
				state, label = "paused", "外网未放行"
				if client, e := s.gateClient(); e == nil {
					if gate, e := client.Status(ctx); e == nil {
						if gate.Mode == cage.GateChecking {
							state, label = "checking", "正在检查"
						} else if gate.Mode == cage.GateOpen && gate.Report != nil && gate.Report.Authorizes(gate.RunID, cfg.Fingerprint(), time.Now()) == nil && time.Now().Before(gate.Deadline()) {
							state, label = "ready", "已联网"
						}
					}
				}
				label = s.networkStateLabel(state, label)
			}
		}
	}
	return proxySnapshot{state, label, running, active, live}
}

// networkStateLabel words the proxy state with the network explanation.
// Clients switch on state, which never changes here; only the label does.
func (s *Server) networkStateLabel(state, label string) string {
	s.mu.Lock()
	explanation := s.safety.Explanation
	s.mu.Unlock()
	if explanation == nil {
		return label
	}
	switch {
	case state == "ready" && explanation.State == networkUnconfirmed:
		return "已联网，监测重试中"
	case state != "paused":
		return label
	case explanation.State == networkWaitingMemory && explanation.MemoryCause == memoryCauseBrowser:
		return "外网未放行：浏览器内存不足，等待自动重检"
	case explanation.State == networkWaitingMemory:
		return "外网未放行：环境内存不足，等待自动重检"
	case explanation.State == networkRecheckScheduled:
		return "外网未放行：等待自动重检"
	case explanation.State == networkRechecking:
		return "外网未放行：正在自动重检"
	case explanation.State == networkCheckRequired:
		return "外网未放行：需要重新检测"
	case explanation.State == networkPausedState:
		return "外网已手动暂停"
	}
	return label
}
func (s *Server) proxyMutation(w http.ResponseWriter, r *http.Request) {
	var input proxyInput
	if !readJSON(w, r, &input, 12<<20) {
		return
	}
	action := r.PathValue("action")
	allowed := map[string]bool{"import": true, "refresh": true, "edit": true, "delete": true, "select": true, "restart": true, "stop": true, "route": true, "auto": true}
	if !allowed[action] {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	pauseVersion := s.safety.pauseVersion
	s.mu.Unlock()
	s.launch(w, "proxy", func() error { return s.changeProxy(action, input, &pauseVersion) })
}
func subscriptionClient(host bool, cfg cage.Config, p managedproxy.Store) (*http.Client, error) {
	if host {
		return managedproxy.BootstrapClient(), nil
	}
	if err := p.CheckApplied(cfg.ProxyURL, cfg.ProxyRevision); err != nil {
		return nil, err
	}
	e, err := cage.NewEgress(cfg)
	if err != nil {
		return nil, err
	}
	return &http.Client{Transport: &http.Transport{Proxy: nil, DialContext: e.DialContext}, Timeout: 30 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 3 || r.URL.Scheme != "https" || r.URL.User != nil {
			return errors.New("订阅重定向被拒绝")
		}
		return nil
	}}, nil
}
func (s *Server) changeProxy(action string, in proxyInput, resumeVersion *uint64) error {
	if action == "refresh" {
		s.recordProxyRefreshAttempt(in.ID)
	}
	p, err := managedproxy.Load(s.profile)
	if err != nil {
		return err
	}
	cfg, err := loadConfig(s.configPath)
	if err != nil {
		return err
	}
	ctx := s.operationContext()
	if action == "stop" {
		if err = s.closeProxyGate("内置代理已停止，外网保持关闭"); err != nil {
			return err
		}
		return managedproxy.Stop(s.profile)
	}
	if action == "select" || action == "restart" || action == "route" || action == "auto" {
		if action != "restart" {
			p.Mode, p.AutoSource, p.Selected, p.Chain, p.RouteHops = "", "", "", nil, nil
		}
		if action == "auto" {
			p.Mode, p.AutoSource = managedproxy.ModeAuto, in.SourceID
			if in.SourceID == "" {
				return errors.New("请选择代理来源或全部来源")
			}
			if err := p.ValidateSelection(); err != nil {
				return err
			}
		}
		if action == "route" && len(in.Hops) > 0 {
			if len(in.NodeIDs) > 0 {
				return errors.New("请只提交一种代理链配置")
			}
			if err := p.SetRouteHops(in.Hops); err != nil {
				return err
			}
		} else if action == "route" {
			if len(in.NodeIDs) == 0 {
				return errors.New("请至少选择一个最终出口")
			}
			p.Chain = append([]string(nil), in.NodeIDs...)
			p.Selected = p.Chain[len(p.Chain)-1]
			if _, err := p.Route(); err != nil {
				return err
			}
		}
		if action == "select" {
			if _, ok := p.Find(in.NodeID); !ok {
				return errors.New("所选节点已不存在，请刷新列表")
			}
			// select 表示单节点出口：替换（而非改写）现有链，避免把所选节点
			// 追加到已含该节点的链里造成重复；需要多跳请使用 route。
			p.Selected = in.NodeID
			p.Chain = nil
		}
		if in.Port != 0 {
			if in.Port < 1024 || in.Port > 65535 {
				return errors.New("代理端口应为 1024–65535")
			}
			p.Port = in.Port
		}
		return s.applyProxy(p, cfg, resumeVersion, action != "restart")
	}
	wasApplied := p.CheckApplied(cfg.ProxyURL, cfg.ProxyRevision) == nil
	wasAuto := p.IsAuto()
	index := -1
	for i, src := range p.Sources {
		if src.ID == in.ID {
			index = i
			break
		}
	}
	if action == "delete" {
		if index < 0 {
			return errors.New("订阅来源不存在")
		}
		if !wasAuto && len(p.Chain) > 1 {
			for _, id := range p.Chain {
				for _, n := range p.Sources[index].Nodes {
					if n.ID == id {
						return errors.New("该来源包含当前代理链中的节点，请先选择并应用其他来源的节点")
					}
				}
			}
		}
		p.Sources = append(p.Sources[:index], p.Sources[index+1:]...)
		if len(p.RouteHops) > 0 {
			if err := p.ValidateSelection(); err != nil {
				return errors.New("当前代理链使用了该来源，请先调整代理链")
			}
		}
		if !p.HasSelection() {
			p.Selected, p.Chain, p.RouteHops, p.Mode, p.AutoSource = "", nil, nil, "", ""
		}
	} else if action == "edit" {
		if index < 0 {
			return errors.New("订阅来源不存在")
		}
		if strings.TrimSpace(in.Name) == "" || len(in.Name) > 100 || in.Interval < 0 || in.Interval > 168 {
			return errors.New("名称或更新间隔无效")
		}
		p.Sources[index].Name = strings.TrimSpace(in.Name)
		p.Sources[index].Interval = in.Interval
		if in.URL != "" {
			u, e := url.Parse(in.URL)
			if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
				return errors.New("订阅需要完整的 HTTPS 网址")
			}
			p.Sources[index].URL = in.URL
		}
		return p.Save(s.profile)
	} else {
		var data []byte
		usage := ""
		if action == "refresh" {
			if index < 0 || p.Sources[index].URL == "" {
				return errors.New("该来源没有订阅链接")
			}
			src := p.Sources[index]
			in.Name, in.URL, in.Interval = src.Name, src.URL, src.Interval
		} else {
			data = []byte(in.Content)
			in.ID = ""
		}
		if in.URL != "" {
			s.setMessage("正在下载节点订阅…")
			client, e := subscriptionClient(in.HostDownload, cfg, p)
			if e != nil {
				s.proxySourceFailure(in.ID, e)
				return e
			}
			defer client.CloseIdleConnections()
			data, usage, err = fetchProxySource(ctx, client, in.URL)
			if err != nil {
				if index >= 0 {
					p.Sources[index].Error = err.Error()
					p.Sources[index].Attempted = time.Now()
					_ = p.Save(s.profile)
				}
				return err
			}
		}
		if err = p.Import(in.Name, in.URL, data, in.ID, in.Interval, usage); err != nil {
			s.proxySourceFailure(in.ID, err)
			return err
		}
		candidate := p
		if !candidate.IsAuto() && candidate.Selected == "" {
			candidate.Selected = candidate.Sources[0].Nodes[0].ID
		}
		if err = validateProxyCore(ctx, s.profile, candidate); err != nil {
			s.proxySourceFailure(in.ID, err)
			return err
		}
	}
	if wasApplied || wasAuto && !p.IsAuto() {
		if !p.HasSelection() {
			if err = s.closeProxyGate("当前节点已被移除，请选择新节点"); err != nil {
				return err
			}
			if err = managedproxy.Stop(s.profile); err != nil {
				return err
			}
			return p.Save(s.profile)
		}
		if wasAuto && p.AutoSourceID() != managedproxy.AllSources && (action == "import" || in.ID != p.AutoSourceID()) {
			return p.Save(s.profile)
		}
		if action == "refresh" && in.scheduled && !s.vmRunning() {
			return p.Save(s.profile)
		}
		// An applied import or refresh validated this exact selection above.
		if action == "import" || action == "refresh" {
			return s.applyValidatedProxy(p, cfg, resumeVersion, false)
		}
		return s.applyProxy(p, cfg, resumeVersion, false)
	}
	return p.Save(s.profile)
}

func (s *Server) proxySourceFailure(id string, failure error) {
	if id == "" {
		return
	}
	p, err := managedproxy.Load(s.profile)
	if err != nil {
		return
	}
	for i := range p.Sources {
		if p.Sources[i].ID == id {
			p.Sources[i].Error = failure.Error()
			p.Sources[i].Attempted = time.Now()
			_ = p.Save(s.profile)
			return
		}
	}
}
func (s *Server) closeProxyGate(reason string) error {
	if !s.vmRunning() {
		return nil
	}
	return s.revokeNetworkNow(reason, false)
}

func (s *Server) activateProxy(p managedproxy.Store, old cage.Config) (returned error) {
	// The explicit start operation already requested networking. A pause made
	// after that request must survive any core recovery within the start.
	return s.applyProxy(p, old, nil, false)
}

func (s *Server) applyProxy(p managedproxy.Store, old cage.Config, resumeVersion *uint64, selectExit bool) error {
	s.setMessage("正在验证节点配置…")
	if err := validateProxyCore(s.operationContext(), s.profile, p); err != nil {
		return err
	}
	return s.applyValidatedProxy(p, old, resumeVersion, selectExit)
}

func (s *Server) applyValidatedProxy(p managedproxy.Store, old cage.Config, resumeVersion *uint64, selectExit bool) (returned error) {
	ctx := s.operationContext()
	previous, err := managedproxy.Load(s.profile)
	if err != nil {
		return err
	}
	if p.Port != previous.Port || old.ProxyURL != p.Endpoint() {
		if err := checkProxyPortOwner(s.profile, p.Port); err != nil {
			return err
		}
	}
	// Changing the endpoint requires an environment restart; node-only switches
	// keep its SSH sessions and VM alive and revoke the gate synchronously.
	restartVM := s.vmRunning() && old.ProxyURL != p.Endpoint()
	if err := s.closeProxyGate("代理节点切换中，旧连接及检测授权已关闭"); err != nil {
		return err
	}
	if restartVM {
		if err := s.stopEnvironment(); err != nil {
			return err
		}
	}
	s.setMessage("正在应用内置代理节点…")
	if err := managedproxy.Stop(s.profile); err != nil {
		return err
	}
	committed := false
	defer func() {
		if returned != nil && !committed {
			_ = previous.Save(s.profile)
			_ = writePrivate(s.configPath, old)
		}
	}()
	p.Revision = managedproxy.Token()
	cfg := old
	cfg.ExitPolicy = selectProxyExitPolicy(&p, previous, old.ExitPolicy, selectExit)
	if err := p.Save(s.profile); err != nil {
		return err
	}
	cfg.ProxyURL = p.Endpoint()
	cfg.ProxyRevision = p.Revision
	if err := writePrivate(s.configPath, cfg); err != nil {
		return err
	}
	if err := startProxyCore(ctx, s.profile, p); err != nil {
		return err
	}
	committed = true
	if resumeVersion != nil {
		if err := s.resumeNetworkIntentAt(*resumeVersion); err != nil {
			return err
		}
	}
	s.mu.Lock()
	// Only a user request may resume networking, and a later pause wins even
	// when it arrived while subscription download or core startup was pending.
	paused := s.networkPaused
	s.exitProbeError = ""
	s.locationError = ""
	s.location = nil
	s.safety.Report = nil
	s.mu.Unlock()
	if s.vmRunning() {
		client, err := s.gateClient()
		if err != nil {
			return err
		}
		state, err := client.SyncProxyRevision(ctx)
		if err != nil {
			return err
		}
		s.publishGate(state)
		if paused {
			return nil
		}
		s.setMessage("节点已应用，正在重新检查环境出口…")
		return s.runSafetyCheck()
	}
	if restartVM {
		return s.startEnvironment(false)
	}
	s.setMessage("节点已应用；启动 Super Cage 环境后完成联网检查")
	return nil
}

// Retesting changes the live group without replacing the core or the VM.
// Revoke an open grant before the switch and run the normal check separately.
func (s *Server) proxyRetest(w http.ResponseWriter, r *http.Request) {
	if !readJSON(w, r, &struct{}{}) {
		return
	}
	if !s.op.TryLock() {
		http.Error(w, errJobBusy.Error(), http.StatusConflict)
		return
	}
	defer s.op.Unlock()
	if s.busy() {
		http.Error(w, errJobBusy.Error(), http.StatusConflict)
		return
	}
	cfg, err := loadConfig(s.configPath)
	if err != nil {
		requestError(w, err)
		return
	}
	p, err := managedproxy.Applied(s.profile, cfg.ProxyURL, cfg.ProxyRevision)
	if err != nil {
		requestError(w, err)
		return
	}
	if !p.IsAuto() {
		requestError(w, errors.New("请先应用整份最低延迟"))
		return
	}
	snapshot := s.proxyState(r.Context(), p, cfg)
	if !snapshot.running {
		requestError(w, errProxyDelay)
		return
	}
	if err := s.closeProxyGate("正在重新优选节点，等待出口检查"); err != nil {
		requestError(w, err)
		return
	}
	delays, err := managedproxy.RetestAutoGroup(r.Context(), s.profile)
	if err != nil {
		requestError(w, errors.New("整组测速失败，请检查节点连接后重试"))
		return
	}
	id, ok := managedproxy.ActiveNode(r.Context(), s.profile, p)
	if !ok {
		requestError(w, errProxyDelay)
		return
	}
	if snapshot.state == "ready" {
		if _, err := s.submitJob("proxy-network", s.runSafetyCheck); err != nil {
			requestError(w, err)
			return
		}
	}
	n, _ := p.Find(id)
	jsonReply(w, map[string]any{"active_node": id, "active_node_name": n.Name, "delay": delays[id], "delays": delays, "revision": p.Revision})
}

func (s *Server) proxyDelay(w http.ResponseWriter, r *http.Request) {
	var in proxyInput
	if !readJSON(w, r, &in) {
		return
	}
	delay, err := s.proxyNodeDelay(r.Context(), in.NodeID)
	if err != nil {
		requestError(w, err)
		return
	}
	jsonReply(w, map[string]int{"delay": delay})
}

var (
	errProxyNodeMissing = errors.New("节点不存在")
	errProxyDelay       = errors.New("节点未载入核心或测速失败；请先应用节点以载入当前列表")
)

func (s *Server) proxyNodeDelay(ctx context.Context, id string) (int, error) {
	p, err := managedproxy.Load(s.profile)
	if err != nil {
		return 0, err
	}
	if id == "" || id == managedproxy.Group || p.IsAuto() && id == p.SelectionKey() {
		id = p.Selected
		if p.IsAuto() {
			var ok bool
			id, ok = managedproxy.ActiveNode(ctx, s.profile, p)
			if !ok {
				return 0, errProxyDelay
			}
		}
	}
	if _, ok := p.Find(id); !ok {
		return 0, errProxyNodeMissing
	}
	var v struct {
		Delay int `json:"delay"`
	}
	if err = managedproxy.API(ctx, s.profile, "GET", "/proxies/"+url.PathEscape(id)+"/delay?timeout=5000&url="+url.QueryEscape(managedproxy.DelayURL), nil, &v); err != nil {
		return 0, errProxyDelay
	}
	return v.Delay, nil
}
func (s *Server) proxyConnections(w http.ResponseWriter, r *http.Request) {
	var response struct {
		Upload      int64 `json:"uploadTotal"`
		Download    int64 `json:"downloadTotal"`
		Connections []struct {
			ID       string `json:"id"`
			Upload   int64  `json:"upload"`
			Download int64  `json:"download"`
			Metadata struct {
				Network string `json:"network"`
				Host    string `json:"host"`
				IP      string `json:"destinationIP"`
				Port    string `json:"destinationPort"`
			} `json:"metadata"`
		} `json:"connections"`
	}
	if err := managedproxy.API(r.Context(), s.profile, "GET", "/connections", nil, &response); err != nil {
		jsonReply(w, map[string]any{"connections": []any{}, "uploadTotal": 0, "downloadTotal": 0})
		return
	}
	items := []any{}
	for i, c := range response.Connections {
		if i >= 100 {
			break
		}
		host := c.Metadata.Host
		if host == "" {
			host = c.Metadata.IP
		}
		items = append(items, map[string]any{"id": c.ID, "host": host, "port": c.Metadata.Port, "network": c.Metadata.Network, "upload": c.Upload, "download": c.Download})
	}
	jsonReply(w, map[string]any{"connections": items, "uploadTotal": response.Upload, "downloadTotal": response.Download})
}
func (s *Server) proxyLogs(w http.ResponseWriter, r *http.Request) {
	p, err := managedproxy.Load(s.profile)
	if err != nil {
		requestError(w, err)
		return
	}
	// Whitelisted lifecycle messages avoid publishing upstream raw log lines,
	// which can contain subscription secrets, credentials and host paths.
	lines := []string{"客机公网 UDP、IPv6、ICMP：阻断", "业务 DNS：经选定节点转发", "代理基础设施 DNS：" + strings.Join(managedproxy.BootstrapDNSURLs(), "、") + "（主机网络，并行查询）"}
	if p.IsAuto() {
		lines = append(lines, "整份最低延迟 · "+p.AutoSourceName())
	}
	if live, err := managedproxy.RunningSelection(r.Context(), s.profile, p); err == nil {
		if p.IsAuto() {
			n, _ := p.Find(live.NodeID)
			lines = append(lines, "当前优选节点："+n.Name)
		}
		lines = append(lines, "内置核心运行中；已读回当前节点选择")
	} else {
		lines = append(lines, "内置核心未就绪；不会直连回退")
	}
	for _, src := range p.Sources {
		lines = append(lines, src.Updated.Format("2006-01-02 15:04")+" · "+src.Name+" · "+src.Error)
	}
	s.mu.Lock()
	if issue := s.currentNetworkErrorLocked(); issue != "" {
		lines = append(lines, issue)
	}
	s.mu.Unlock()
	jsonReply(w, map[string]any{"lines": lines})
}

const proxySubscriptionRetryInterval = 15 * time.Minute

func (s *Server) recordProxyRefreshAttempt(id string) {
	if id == "" {
		return
	}
	now := time.Now()
	s.mu.Lock()
	if s.proxyRefreshAttempted == nil {
		s.proxyRefreshAttempted = map[string]time.Time{}
	}
	for key, at := range s.proxyRefreshAttempted {
		if now.Sub(at) > proxySubscriptionRetryInterval {
			delete(s.proxyRefreshAttempted, key)
		}
	}
	s.proxyRefreshAttempted[id] = now
	s.mu.Unlock()
}

func (s *Server) proxyDueSource(p managedproxy.Store) (managedproxy.Source, bool) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, src := range p.Sources {
		if src.URL == "" || src.Interval <= 0 || now.Sub(src.Updated) < time.Duration(src.Interval)*time.Hour {
			continue
		}
		attempted := src.Attempted
		if at := s.proxyRefreshAttempted[src.ID]; at.After(attempted) {
			attempted = at
		}
		if now.Sub(attempted) > proxySubscriptionRetryInterval {
			return src, true
		}
	}
	return managedproxy.Source{}, false
}

func (s *Server) refreshProxySubscriptions() {
	if s.busy() {
		return
	}
	p, err := managedproxy.Load(s.profile)
	if err != nil {
		return
	}
	src, due := s.proxyDueSource(p)
	if !due {
		return
	}
	// Automatic refresh never opts into a host-network fallback.
	if _, err := s.submitJob("proxy-update", func() error {
		return s.changeProxy("refresh", proxyInput{ID: src.ID, scheduled: true}, nil)
	}); err == nil {
		s.recordProxyRefreshAttempt(src.ID)
	}
}

func (s *Server) checkProxyHealth() {
	if s.busy() {
		return
	}
	cfg, err := loadConfig(s.configPath)
	if !s.vmRunning() {
		return
	}
	if err != nil {
		_ = s.closeProxyGate("代理配置无法读取，外网保持关闭")
		return
	}
	p, err := managedproxy.Load(s.profile)
	ctx, cancel := context.WithTimeout(s.lifetimeContext(), 2*time.Second)
	defer cancel()
	applied := err == nil && p.CheckApplied(cfg.ProxyURL, cfg.ProxyRevision) == nil
	if applied && proxyCoreRunning(ctx, s.profile, p) {
		return
	}
	_ = s.closeProxyGate("内置代理已中断或节点状态变化，请重试应用节点")
	s.mu.Lock()
	s.safety.monitorError = "内置代理未就绪；外网保持关闭"
	s.mu.Unlock()
	if applied {
		s.requestWorkbenchProxyRecovery()
	}
}
