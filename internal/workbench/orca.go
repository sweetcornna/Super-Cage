package workbench

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/sylvinus/agent-vm/internal/containerenv"
	"github.com/sylvinus/agent-vm/internal/localorca"
)

const (
	orcaStatusTTL  = 10 * time.Second
	orcaOpenMinGap = 1500 * time.Millisecond
)

var (
	orcaMemLimitRe = regexp.MustCompile(`^\d+[KMGT]$`)
	orcaVersionRe  = regexp.MustCompile(`^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$`)
)

// orcaConfig persists the user's opt-in Orca Server (stablyai/orca server-only
// orcad) preferences. Disabled by default: zero guest SSH calls, zero tunnels,
// and zero background overhead until enabled.
type orcaConfig struct {
	Enabled           bool              `json:"enabled"`
	GuestPort         int               `json:"guest_port"`
	HostTunnelPort    int               `json:"host_tunnel_port,omitempty"`
	AutoTunnelPort    int               `json:"auto_tunnel_port,omitempty"`
	BindMode          string            `json:"bind_mode"` // loopback | tailscale
	ServerName        string            `json:"server_name,omitempty"`
	AutoSyncProjects  bool              `json:"auto_sync_projects"`
	TerminalMemoryMax string            `json:"terminal_memory_max,omitempty"`
	AccountBindings   map[string]string `json:"account_bindings,omitempty"`
	PairedEnvID       string            `json:"paired_env_id,omitempty"`
	RunIntent         *orcaRunIntent    `json:"run_intent,omitempty"`
}

func defaultOrcaServerName(profileDir string) string {
	base := strings.TrimSpace(filepath.Base(profileDir))
	var b strings.Builder
	for _, r := range base {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		}
	}
	clean := b.String()
	if clean == "" || clean == "." || clean == ".." {
		return "Super Cage"
	}
	name := "Super Cage (" + clean + ")"
	if len(name) > 64 {
		name = name[:64]
	}
	if _, err := localorca.ValidateEnvironmentName(name); err != nil {
		return "Super Cage"
	}
	return name
}

func defaultOrcaConfig(profileDir string) orcaConfig {
	return orcaConfig{
		Enabled:          false,
		GuestPort:        defaultOrcaPort,
		HostTunnelPort:   0,
		BindMode:         "loopback",
		ServerName:       defaultOrcaServerName(profileDir),
		AutoSyncProjects: true,
		AccountBindings: map[string]string{
			"claude":      "auto",
			"codex":       "auto",
			"antigravity": "auto",
			"opencode":    "auto",
		},
	}
}

func (c orcaConfig) normalized(profileDir string) orcaConfig {
	if c.GuestPort < 1024 || c.GuestPort > 65535 {
		c.GuestPort = defaultOrcaPort
	}
	if c.HostTunnelPort != 0 && (c.HostTunnelPort < 1024 || c.HostTunnelPort > 65535) {
		c.HostTunnelPort = 0
	}
	if c.AutoTunnelPort < 1024 || c.AutoTunnelPort > 65535 {
		c.AutoTunnelPort = 0
	}
	if c.BindMode != "loopback" && c.BindMode != "tailscale" {
		c.BindMode = "loopback"
	}
	if strings.TrimSpace(c.ServerName) == "" {
		c.ServerName = defaultOrcaServerName(profileDir)
	}
	if c.AccountBindings == nil {
		c.AccountBindings = map[string]string{}
	}
	return c
}

func (c orcaConfig) effectiveTunnelPort() int {
	if c.BindMode == "tailscale" {
		return 0
	}
	if c.HostTunnelPort != 0 {
		return c.HostTunnelPort
	}
	return c.AutoTunnelPort
}

type orcaGuestStatus struct {
	Installed   bool              `json:"installed"`
	BinaryPath  string            `json:"binary_path,omitempty"`
	Version     string            `json:"version,omitempty"`
	Running     bool              `json:"running"`
	PID         int               `json:"pid,omitempty"`
	Port        int               `json:"port,omitempty"`
	BindIP      string            `json:"bind_ip,omitempty"`
	BindMode    string            `json:"bind_mode,omitempty"`
	HasRollback bool              `json:"has_rollback,omitempty"`
	TailscaleIP string            `json:"tailscale_ip,omitempty"`
	Embedded    bool              `json:"embedded_tailnet,omitempty"`
	Platform    string            `json:"platform,omitempty"`
	Accounts    map[string]string `json:"accounts,omitempty"`
	ConfigKey   string            `json:"config_key,omitempty"`
}

type orcaProbeCall struct {
	done       chan struct{}
	port       int
	forced     bool
	generation uint64
	status     orcaGuestStatus
	err        error
}

type orcaManager struct {
	opMu             sync.Mutex
	mu               sync.Mutex
	configLoaded     bool
	config           orcaConfig
	statusCache      orcaGuestStatus
	statusAt         time.Time
	statusGeneration uint64
	probeInflight    *orcaProbeCall
	activeBindings   map[string]string
	codexBridge      *orcaCodexBridge
	tunnel           *orcaTunnel
	lastOpenAt       time.Time
	// Test seams (nil in production).
	localDetect      func() localorca.Installation
	localClient      *localorca.Client
	tunnelDialHook   func(ctx context.Context, guestPort int) (string, error)
	restorePortProbe func(ctx context.Context, address string, port int) (bool, error)
}

func (s *Server) detectLocalOrca() localorca.Installation {
	if fn := s.orca.localDetect; fn != nil {
		return fn()
	}
	return localorca.Detect()
}

func (s *Server) localOrcaClient(inst localorca.Installation) *localorca.Client {
	if c := s.orca.localClient; c != nil {
		return c
	}
	return localorca.NewClient(inst)
}

func (s *Server) loadOrcaConfigLocked() (orcaConfig, error) {
	m := &s.orca
	if m.configLoaded {
		cp := m.config.normalized(s.profile)
		cp.AccountBindings = maps.Clone(cp.AccountBindings)
		return cp, nil
	}
	cfg := defaultOrcaConfig(s.profile)
	data, err := os.ReadFile(filepath.Join(s.profile, "orca.json"))
	if os.IsNotExist(err) {
		m.config, m.configLoaded = cfg, true
		cp := cfg
		cp.AccountBindings = maps.Clone(cfg.AccountBindings)
		return cp, nil
	}
	if err != nil || json.Unmarshal(data, &cfg) != nil {
		return cfg, errors.New("Orca 配置文件无法读取，请检查配置目录")
	}
	cfg = cfg.normalized(s.profile)
	m.config = cfg
	m.configLoaded = true
	cp := cfg
	cp.AccountBindings = maps.Clone(cfg.AccountBindings)
	return cp, nil
}

func (s *Server) saveOrcaConfigLocked(cfg orcaConfig) error {
	clean := cfg.normalized(s.profile)
	clean.AccountBindings = maps.Clone(clean.AccountBindings)
	if err := writePrivate(filepath.Join(s.profile, "orca.json"), clean); err != nil {
		return errors.New("Orca 设置未能保存，请检查磁盘空间和权限")
	}
	s.orca.config = clean
	s.orca.configLoaded = true
	if bridge := s.orca.codexBridge; bridge != nil && !orcaCodexBridgeEnabled(clean) {
		bridge.cancel()
		s.orca.codexBridge = nil
	}
	return nil
}

func (s *Server) invalidateOrcaStatus() {
	s.orca.mu.Lock()
	s.orca.statusAt = time.Time{}
	s.orca.statusGeneration++
	s.orca.mu.Unlock()
}

func (s *Server) orcaLocalDesktopAllowed(r *http.Request) bool {
	if s.clientOnly || containerenv.Configured(s.profile) {
		return false
	}
	if s.windowsGuest != nil && s.windowsGuest.Remote() {
		return false
	}
	if r != nil {
		if r.Header.Get("X-Cage-Remote-Client") == "1" {
			return false
		}
		if _, phoneRoom := s.pairedDevice(r); phoneRoom != nil {
			return false
		}
	}
	return true
}

func (s *Server) ensureOrcaHostTunnelPort(ctx context.Context, cfg *orcaConfig) bool {
	if cfg.BindMode == "tailscale" {
		return false
	}
	// Lima 会在客机开始监听后自动转发同号端口。分配时它可能仍然空闲。
	// 手动配对链接没有 PairedEnvID。曾成功开启的隧道在恢复时也要保留地址。
	lima := s.macosGuest == nil && s.windowsGuest == nil && !containerenv.Configured(s.profile)
	remembered := cfg.PairedEnvID != "" || cfg.RunIntent != nil && cfg.RunIntent.Tunnel
	if cfg.HostTunnelPort != 0 || cfg.AutoTunnelPort != 0 && (!lima || remembered || cfg.AutoTunnelPort != cfg.GuestPort) {
		return false
	}
	reserved := map[int]bool{}
	if inst := s.detectLocalOrca(); inst.Installed && inst.CLIPath != "" {
		scanCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		reserved = s.localOrcaClient(inst).UsedLoopbackPorts(scanCtx)
		cancel()
	}
	if lima {
		reserved[cfg.GuestPort] = true
	}
	cfg.AutoTunnelPort = pickFreeOrcaTunnelPort(defaultOrcaPort, reserved)
	return true
}

func (s *Server) orcaProjectGuestPaths() []string {
	paths, err := s.projectPaths()
	if err != nil {
		if cur := s.workspace(); cur != "" {
			paths = []string{cur}
		}
	}
	out := make([]string, 0, len(paths))
	seen := map[string]bool{}
	for _, hostPath := range paths {
		if strings.TrimSpace(hostPath) == "" {
			continue
		}
		guestPath := strings.TrimSpace(s.cliWorkspace(hostPath))
		if guestPath == "" || !strings.HasPrefix(guestPath, "/") || seen[guestPath] {
			continue
		}
		seen[guestPath] = true
		out = append(out, guestPath)
	}
	return out
}

func (s *Server) probeOrcaStatus(ctx context.Context, port int, force bool) (orcaGuestStatus, error) {
	m := &s.orca
	for {
		m.mu.Lock()
		if !force && !m.statusAt.IsZero() && time.Since(m.statusAt) < orcaStatusTTL && m.statusCache.Port == port {
			cached := m.statusCache
			m.mu.Unlock()
			return cached, nil
		}
		if call := m.probeInflight; call != nil && call.port == port && call.generation == m.statusGeneration {
			if !force || call.forced {
				m.mu.Unlock()
				select {
				case <-ctx.Done():
					return orcaGuestStatus{}, ctx.Err()
				case <-call.done:
					return call.status, call.err
				}
			}
			m.mu.Unlock()
			select {
			case <-ctx.Done():
				return orcaGuestStatus{}, ctx.Err()
			case <-call.done:
				continue
			}
		}
		call := &orcaProbeCall{done: make(chan struct{}), port: port, forced: force, generation: m.statusGeneration}
		bindMode := m.config.BindMode
		m.probeInflight = call
		m.mu.Unlock()

		ensureCtx, ensureCancel := context.WithTimeout(s.lifetimeContext(), coldEnsureTimeout)
		err := s.ensureAgentRuntime(ensureCtx)
		ensureCancel()
		var st orcaGuestStatus
		if err == nil {
			probeCtx, cancel := context.WithTimeout(s.lifetimeContext(), statusProbeTimeout)
			err = s.runAgentRuntime(probeCtx, "orca-status", map[string]any{"port": port, "bind_mode": bindMode}, &st)
			cancel()
		}
		if err == nil && st.Port == 0 {
			st.Port = port
		}
		m.mu.Lock()
		changed := false
		if m.statusGeneration != call.generation {
			st, err = orcaGuestStatus{}, errors.New("Orca Server 状态已变化，请重试")
		} else if err == nil && m.probeInflight == call {
			changed = !maps.Equal(m.statusCache.Accounts, st.Accounts)
			m.statusCache = st
			m.statusAt = time.Now()
		}
		call.status, call.err = st, err
		if m.probeInflight == call {
			m.probeInflight = nil
		}
		close(call.done)
		m.mu.Unlock()
		if changed {
			s.kickAllLaunchSchedules()
		}
		return st, err
	}
}

func (s *Server) orcaStatusPayload(r *http.Request, force bool) (map[string]any, error) {
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	}
	s.orca.mu.Lock()
	cfg, err := s.loadOrcaConfigLocked()
	activeBindings := maps.Clone(s.orca.activeBindings)
	s.orca.mu.Unlock()
	if err != nil {
		return nil, err
	}

	// CRITICAL: call s.vmRunning() BEFORE s.mu.Lock() to prevent deadlock on Windows guests.
	runningVM := s.vmRunning()
	s.mu.Lock()
	ready := s.ready && !s.closing
	s.mu.Unlock()

	supportsManaged := s.windowsGuest == nil
	localAllowed := s.orcaLocalDesktopAllowed(r)

	var localInst localorca.Installation
	if localAllowed {
		localInst = s.detectLocalOrca()
	}
	canAutoPair := localAllowed && localInst.Installed && localInst.CLIPath != "" && supportsManaged

	var st orcaGuestStatus
	probeErr := ""
	// Zero guest overhead while disabled unless caller explicitly forces a check.
	if (cfg.Enabled || force) && ready && runningVM && supportsManaged {
		pCtx, cancel := context.WithTimeout(ctx, s.statusProbeWaitTimeout())
		st, err = s.probeOrcaStatus(pCtx, cfg.GuestPort, force)
		cancel()
		if err != nil {
			probeErr = err.Error()
		}
	}

	tunnelActive, tunnelPort := s.orcaTunnelSnapshot()
	effectiveTunnelPort := cfg.effectiveTunnelPort()
	if tunnelPort > 0 {
		effectiveTunnelPort = tunnelPort
	}
	tunnelEndpoint := ""
	if cfg.BindMode == "tailscale" {
		effectiveTunnelPort = 0
		if addr, err := orcaPrivateAddress(cfg, st); err == nil {
			tunnelEndpoint = "ws://" + addr
		}
	} else if effectiveTunnelPort > 0 {
		tunnelEndpoint = fmt.Sprintf("ws://127.0.0.1:%d", effectiveTunnelPort)
	}

	paired := cfg.PairedEnvID != "" && tunnelEndpoint != ""
	pairedName := ""
	if canAutoPair && cfg.Enabled && tunnelEndpoint != "" {
		checkCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		if env, findErr := s.localOrcaClient(localInst).FindEnvironmentByEndpoint(checkCtx, tunnelEndpoint); findErr == nil && env != nil {
			paired = true
			pairedName = env.Name
		} else if findErr == nil {
			paired = false
		}
		cancel()
	}

	bridge := s.orcaCodexBridgeView()
	return map[string]any{
		"enabled":                      cfg.Enabled,
		"guest_port":                   cfg.GuestPort,
		"host_tunnel_port":             cfg.HostTunnelPort,
		"bind_mode":                    cfg.BindMode,
		"server_name":                  cfg.ServerName,
		"auto_sync_projects":           cfg.AutoSyncProjects,
		"terminal_memory_max":          cfg.TerminalMemoryMax,
		"account_bindings":             cfg.AccountBindings,
		"installed":                    st.Installed,
		"version":                      st.Version,
		"running":                      st.Running,
		"bind_ip":                      st.BindIP,
		"tailscale_ip":                 st.TailscaleIP,
		"has_rollback":                 st.HasRollback,
		"tunnel_active":                tunnelActive,
		"tunnel_port":                  effectiveTunnelPort,
		"tunnel_endpoint":              tunnelEndpoint,
		"paired":                       paired,
		"paired_name":                  pairedName,
		"local_desktop":                localInst,
		"can_auto_pair":                canAutoPair,
		"download_url":                 localorca.DownloadURL,
		"active_bindings":              activeBindings,
		"codex_bridge":                 bridge,
		"codex_registration_supported": bridge.RegistrationSupported && orcaCodexBridgeEnabled(cfg),

		"error":            probeErr,
		"vm_running":       runningVM,
		"ready":            ready,
		"supports_managed": supportsManaged,
		"is_macos_guest":   s.macosGuest != nil,
	}, nil
}

func (s *Server) orcaStatusHTTP(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("force") == "1"
	payload, err := s.orcaStatusPayload(r, force)
	if err != nil {
		requestError(w, err)
		return
	}
	jsonReply(w, payload)
}

func (s *Server) orcaConfigHTTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled           *bool             `json:"enabled"`
		GuestPort         *int              `json:"guest_port"`
		HostTunnelPort    *int              `json:"host_tunnel_port"`
		BindMode          string            `json:"bind_mode"`
		ServerName        *string           `json:"server_name"`
		AutoSyncProjects  *bool             `json:"auto_sync_projects"`
		TerminalMemoryMax *string           `json:"terminal_memory_max"`
		AccountBindings   map[string]string `json:"account_bindings"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	s.orca.opMu.Lock()
	defer s.orca.opMu.Unlock()

	s.orca.mu.Lock()
	cfg, err := s.loadOrcaConfigLocked()
	s.orca.mu.Unlock()
	if err != nil {
		requestError(w, err)
		return
	}

	prevEnabled, prevGuestPort, prevHostPort, prevBind := cfg.Enabled, cfg.GuestPort, cfg.HostTunnelPort, cfg.BindMode
	var closeTunnel bool

	if in.Enabled != nil {
		cfg.Enabled = *in.Enabled
		if !cfg.Enabled {
			closeTunnel = true
		}
	}
	if in.GuestPort != nil {
		if *in.GuestPort < 1024 || *in.GuestPort > 65535 {
			requestError(w, errors.New("Orca Server 客机端口须在 1024 到 65535 之间"))
			return
		}
		if cfg.GuestPort != *in.GuestPort {
			closeTunnel = true
		}
		cfg.GuestPort = *in.GuestPort
	}
	if in.HostTunnelPort != nil {
		if *in.HostTunnelPort != 0 && (*in.HostTunnelPort < 1024 || *in.HostTunnelPort > 65535) {
			requestError(w, errors.New("本机隧道端口须为 0（自动分配）或在 1024 到 65535 之间"))
			return
		}
		if cfg.HostTunnelPort != *in.HostTunnelPort {
			closeTunnel = true
			if *in.HostTunnelPort == 0 && cfg.AutoTunnelPort == cfg.GuestPort {
				cfg.AutoTunnelPort = 0
			}
		}
		cfg.HostTunnelPort = *in.HostTunnelPort
	}
	if in.BindMode != "" {
		if in.BindMode != "loopback" && in.BindMode != "tailscale" {
			requestError(w, errors.New("网络绑定模式无效，仅支持 loopback 或 tailscale"))
			return
		}
		if cfg.BindMode != in.BindMode {
			closeTunnel = true
		}
		cfg.BindMode = in.BindMode
	}
	if in.ServerName != nil {
		cleanName, nameErr := localorca.ValidateEnvironmentName(*in.ServerName)
		if nameErr != nil {
			requestError(w, nameErr)
			return
		}
		cfg.ServerName = cleanName
	}
	if in.AutoSyncProjects != nil {
		cfg.AutoSyncProjects = *in.AutoSyncProjects
	}
	if in.TerminalMemoryMax != nil {
		mem := strings.ToUpper(strings.TrimSpace(*in.TerminalMemoryMax))
		if mem != "" && !orcaMemLimitRe.MatchString(mem) {
			requestError(w, errors.New("终端内存上限格式无效（例如 2G、512M，留空为不限制）"))
			return
		}
		cfg.TerminalMemoryMax = mem
	}
	if in.AccountBindings != nil {
		cleanBindings := map[string]string{}
		for k, v := range in.AccountBindings {
			k = strings.TrimSpace(k)
			v = strings.TrimSpace(v)
			if k != "" && v != "" && len(k) <= 32 && len(v) <= 64 {
				cleanBindings[k] = v
			}
		}
		cfg.AccountBindings = cleanBindings
	}
	if cfg.Enabled && s.windowsGuest != nil {
		requestError(w, errors.New("当前 Windows 原生客机暂不支持托管 Orca Server"))
		return
	}
	if cfg.Enabled {
		s.ensureOrcaHostTunnelPort(r.Context(), &cfg)
	}

	needStopGuest := prevEnabled && (!cfg.Enabled || cfg.GuestPort != prevGuestPort || cfg.BindMode != prevBind)
	if needStopGuest {
		if stopErr := s.stopManagedOrca(r.Context(), prevGuestPort, "orca-stop"); stopErr != nil {
			http.Error(w, fmt.Sprintf("停止原托管 Orca Server 失败，配置未变更: %v", stopErr), http.StatusConflict)
			return
		}
		cfg.RunIntent = &orcaRunIntent{}
	}

	s.orca.mu.Lock()
	saveErr := s.saveOrcaConfigLocked(cfg)
	if saveErr == nil && (needStopGuest || closeTunnel || prevHostPort != cfg.HostTunnelPort) {
		s.orca.activeBindings = nil
	}
	s.orca.mu.Unlock()
	if saveErr != nil {
		requestError(w, saveErr)
		return
	}
	if closeTunnel || needStopGuest {
		s.closeOrcaTunnel()
	}
	s.invalidateOrcaStatus()
	s.watchOrcaCodex()
	payload, err := s.orcaStatusPayload(r, false)
	if err != nil {
		requestError(w, err)
		return
	}
	jsonReply(w, payload)
}

func (s *Server) orcaInstallHTTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Version string `json:"version"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	version := strings.TrimPrefix(strings.TrimSpace(in.Version), "v")
	if strings.EqualFold(version, "latest") {
		version = ""
	} else if strings.EqualFold(version, "match_desktop") || version == "" {
		if s.orcaLocalDesktopAllowed(r) {
			if inst := s.detectLocalOrca(); inst.Version != "" {
				version = inst.Version
			} else {
				version = ""
			}
		} else {
			version = ""
		}
	}
	if version != "" && !orcaVersionRe.MatchString(version) {
		http.Error(w, "无效的 Orca Server 版本号", http.StatusBadRequest)
		return
	}

	running := s.vmRunning()
	s.mu.Lock()
	ready, paused, closing := s.ready, s.networkPaused, s.closing
	s.mu.Unlock()
	if closing || !ready || !running {
		http.Error(w, "请先启动 Cage 环境并等待就绪后再安装 Orca Server", http.StatusConflict)
		return
	}
	if paused && s.macosGuest == nil {
		http.Error(w, "网络已暂停，请先恢复网络连接后再安装 Orca Server", http.StatusConflict)
		return
	}
	if s.windowsGuest != nil {
		http.Error(w, "当前 Windows 原生客机暂不支持一键托管安装 Orca Server", http.StatusConflict)
		return
	}

	s.launch(w, "orca-install", func() error {
		s.orca.opMu.Lock()
		defer s.orca.opMu.Unlock()
		if version != "" {
			s.setMessage(fmt.Sprintf("正在下载并校验官方 Orca Server v%s（服务端专用版）…", version))
		} else {
			s.setMessage("正在下载并校验最新官方 Orca Server（服务端专用版）…")
		}
		if err := s.runAgentRuntimeJob(s.operationContext(), "orca-install", map[string]any{"version": version}); err != nil {
			return errors.New("安装 Orca Server 失败，请查看操作详情排查网络或校验信息")
		}
		s.orca.mu.Lock()
		cfg, err := s.loadOrcaConfigLocked()
		s.orca.mu.Unlock()
		if err == nil {
			cfg.Enabled = true
			s.ensureOrcaHostTunnelPort(s.operationContext(), &cfg)
			s.orca.mu.Lock()
			err = s.saveOrcaConfigLocked(cfg)
			s.orca.mu.Unlock()
		}
		s.invalidateOrcaStatus()
		if err != nil {
			return err
		}
		s.setMessage("Orca Server 安装完成，正在验证状态…")
		return nil
	})
}

func (s *Server) orcaUninstallHTTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PurgeData    bool `json:"purge_data"`
		RemovePaired bool `json:"remove_paired"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	running := s.vmRunning()
	s.mu.Lock()
	ready, closing := s.ready, s.closing
	s.mu.Unlock()
	if closing || !ready || !running {
		http.Error(w, "请先启动 Cage 环境后再卸载 Orca Server", http.StatusConflict)
		return
	}
	if s.windowsGuest != nil {
		http.Error(w, "当前 Windows 原生客机不支持此操作", http.StatusConflict)
		return
	}
	localAllowed := s.orcaLocalDesktopAllowed(r)

	s.launch(w, "orca-uninstall", func() error {
		s.orca.opMu.Lock()
		defer s.orca.opMu.Unlock()
		if err := s.forgetOrcaService(); err != nil {
			return err
		}
		s.closeOrcaTunnel()
		if in.PurgeData {
			s.setMessage("正在停止并彻底卸载 Orca Server（含服务端数据）…")
		} else {
			s.setMessage("正在卸载 Orca Server（保留历史数据与配置）…")
		}
		if err := s.runAgentRuntimeJob(s.operationContext(), "orca-uninstall", map[string]any{"purge_data": in.PurgeData}); err != nil {
			s.invalidateOrcaStatus()
			return errors.New("卸载 Orca Server 失败，请查看操作详情")
		}
		var pairedEnvID string
		s.orca.mu.Lock()
		if cfg, err := s.loadOrcaConfigLocked(); err == nil {
			pairedEnvID = cfg.PairedEnvID
			cfg.Enabled = false
			if in.RemovePaired || in.PurgeData {
				cfg.PairedEnvID = ""
			}
			_ = s.saveOrcaConfigLocked(cfg)
		}
		s.orca.activeBindings = nil
		s.orca.statusCache = orcaGuestStatus{}
		s.orca.statusAt = time.Time{}
		s.orca.statusGeneration++
		s.orca.mu.Unlock()
		s.kickAllLaunchSchedules()

		if in.RemovePaired && localAllowed && pairedEnvID != "" {
			if inst := s.detectLocalOrca(); inst.Installed && inst.CLIPath != "" {
				_ = s.localOrcaClient(inst).RemoveEnvironment(s.operationContext(), pairedEnvID)
			}
		}
		return nil
	})
}

func (s *Server) ensureManagedOrcaRunning(ctx context.Context, restart bool, workspace string) (orcaConfig, orcaGuestStatus, error) {
	s.orca.mu.Lock()
	cfg, err := s.loadOrcaConfigLocked()
	s.orca.mu.Unlock()
	if err != nil {
		return cfg, orcaGuestStatus{}, err
	}
	if !cfg.Enabled {
		return cfg, orcaGuestStatus{}, errors.New("请先在「设置 → 集成」中启用 Orca Server 后再启动服务")
	}
	if !s.vmRunning() && s.agentCLIs.runtimeHook == nil {
		return cfg, orcaGuestStatus{}, errors.New("请先启动 Cage 环境后再运行 Orca Server")
	}
	if s.windowsGuest != nil {
		return cfg, orcaGuestStatus{}, errors.New("当前 Windows 原生客机暂不支持托管 Orca Server")
	}
	if s.ensureOrcaHostTunnelPort(ctx, &cfg) {
		s.orca.mu.Lock()
		err = s.saveOrcaConfigLocked(cfg)
		s.orca.mu.Unlock()
		if err != nil {
			return cfg, orcaGuestStatus{}, err
		}
	}
	if !s.lockProjectOperation(ctx) {
		return cfg, orcaGuestStatus{}, errTerminalBusy
	}
	defer s.op.Unlock()
	s.mu.Lock()
	sealed, closing := s.appUpdateSealed, s.closing
	s.mu.Unlock()
	if sealed {
		return cfg, orcaGuestStatus{}, errAppUpdateSealed
	}
	if closing || s.busy() {
		return cfg, orcaGuestStatus{}, errTerminalNotReady
	}
	if !s.vmRunning() && s.agentCLIs.runtimeHook == nil {
		return cfg, orcaGuestStatus{}, errTerminalNotReady
	}
	epoch, unlocked := s.account.access()
	if !unlocked {
		return cfg, orcaGuestStatus{}, errClaudeAccessLost
	}
	if requestedEpoch, ok := ctx.Value(accountEpochKey{}).(context.Context); ok && requestedEpoch != epoch {
		return cfg, orcaGuestStatus{}, errClaudeAccessLost
	}
	s.noteAppUpdateActivity()

	cfgJSON, _ := json.Marshal([]any{cfg.BindMode, cfg.TerminalMemoryMax, cfg.AccountBindings, false})
	configKey := fmt.Sprintf("%x", sha256.Sum256(cfgJSON))
	// Prior releases put the unrelated Magpie enable switch into this key.
	// Opening the existing process must not restart it merely to migrate that bit.
	legacyJSON, _ := json.Marshal([]any{cfg.BindMode, cfg.TerminalMemoryMax, cfg.AccountBindings, true})
	legacyMagpieKey := fmt.Sprintf("%x", sha256.Sum256(legacyJSON))
	probeCtx, cancelProbe := context.WithTimeout(ctx, s.statusProbeWaitTimeout())
	previous, err := s.probeOrcaStatus(probeCtx, cfg.GuestPort, restart || cfg.BindMode == "tailscale")
	cancelProbe()
	if err != nil {
		return cfg, previous, err
	}
	// A legacy guest process has no config key or account metadata. Keep its
	// existing session on open; an explicit restart adopts recorded bindings.
	// Only a reported, different listen mode replaces a running service.
	sameMode := previous.BindMode == "" || previous.BindMode == cfg.BindMode
	if !restart && previous.Running && sameMode && (previous.ConfigKey == configKey || previous.ConfigKey == legacyMagpieKey || previous.ConfigKey == "") {
		if cfg.AutoSyncProjects {
			if projects := s.orcaProjectGuestPaths(); len(projects) > 0 {
				syncCtx, cancelSync := context.WithTimeout(ctx, 15*time.Second)
				_ = s.runAgentRuntime(syncCtx, "orca-sync-repos", map[string]any{"projects": projects}, nil)
				cancelSync()
			}
		}
		err := s.rememberOrcaService(&cfg, false)
		return cfg, previous, err
	}

	if workspace == "" {
		workspace = s.workspace()
	} else {
		workspace, err = s.projectWorkspace(workspace)
		if err != nil {
			return cfg, orcaGuestStatus{}, err
		}
	}
	guestBindings, labels, err := s.resolveToolAccountBindingsReplacing(cfg.AccountBindings, workspace, "Orca Server", previous.Accounts)
	if err != nil {
		return cfg, orcaGuestStatus{}, err
	}

	var projects []string
	if cfg.AutoSyncProjects {
		projects = s.orcaProjectGuestPaths()
	}

	subcmd := "orca-start"
	if restart {
		subcmd = "orca-restart"
	}
	startCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	stopOnLock := context.AfterFunc(epoch, cancel)
	defer stopOnLock()
	if epoch.Err() != nil {
		return cfg, orcaGuestStatus{}, errClaudeAccessLost
	}
	var st orcaGuestStatus
	err = s.runAgentRuntime(startCtx, subcmd, map[string]any{
		"port":                cfg.GuestPort,
		"bind_mode":           cfg.BindMode,
		"workspace":           s.cliWorkspace(workspace),
		"bindings":            guestBindings,
		"projects":            projects,
		"terminal_memory_max": cfg.TerminalMemoryMax,
		"config_key":          configKey,
	}, &st)
	if err != nil || !st.Running || st.PID <= 0 {
		s.invalidateOrcaStatus()
		s.kickAllLaunchSchedules()
		if err == nil {
			err = errors.New("Orca Server 未报告服务已就绪")
		}
		return cfg, st, err
	}
	st.Port = cfg.GuestPort
	st.Installed = true
	bindingsMatch := maps.Equal(st.Accounts, orcaFixedAccounts(guestBindings))
	s.orca.mu.Lock()
	s.orca.statusCache = st
	s.orca.statusAt = time.Now()
	s.orca.statusGeneration++
	if bindingsMatch {
		s.orca.activeBindings = labels
	} else {
		s.orca.activeBindings = nil
	}
	s.orca.mu.Unlock()
	if !bindingsMatch {
		s.kickAllLaunchSchedules()
		return cfg, st, errors.New("Orca Server 服务绑定与所选账号不一致，请重启服务")
	}
	if st.PID != previous.PID {
		for agentID, id := range st.Accounts {
			if id == "" {
				continue
			}
			switch agentID {
			case "claude":
				s.noteClaudeSelection(id, workspace)
			case "codex":
				if binding, ok := guestBindings[agentID].(map[string]any); ok && binding["codex_native"] == true {
					s.noteCodexSelection(id, workspace)
				} else {
					s.noteAgentSelection(agentID, id, workspace)
				}
			default:
				s.noteAgentSelection(agentID, id, workspace)
			}
		}
	}
	if !maps.Equal(previous.Accounts, st.Accounts) {
		s.kickAllLaunchSchedules()
	}
	s.watchOrcaCodex()
	err = s.rememberOrcaService(&cfg, false)
	return cfg, st, err
}

func (s *Server) stopManagedOrca(ctx context.Context, port int, subcommand string) error {
	if !s.lockProjectOperation(ctx) {
		return errTerminalBusy
	}
	defer s.op.Unlock()
	if err := s.forgetOrcaService(); err != nil {
		return err
	}
	stopCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var result struct {
		SkippedPortMismatch bool `json:"skipped_port_mismatch"`
		Running             bool `json:"running"`
	}
	if (s.vmRunning() || s.agentCLIs.runtimeHook != nil) && s.windowsGuest == nil {
		if err := s.runAgentRuntime(stopCtx, subcommand, map[string]any{"port": port}, &result); err != nil {
			s.invalidateOrcaStatus()
			return err
		}
	}
	if result.SkippedPortMismatch {
		s.invalidateOrcaStatus()
		return errors.New("Orca Server 运行端口已变化，请重试")
	}
	if result.Running {
		s.invalidateOrcaStatus()
		return errors.New("Orca Server 仍在运行，请重试")
	}
	s.orca.mu.Lock()
	s.orca.statusCache = orcaGuestStatus{Port: port}
	s.orca.statusAt = time.Time{}
	s.orca.statusGeneration++
	s.orca.activeBindings = nil
	s.orca.mu.Unlock()
	s.kickAllLaunchSchedules()
	return nil
}

func (s *Server) orcaOpenHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.orcaLocalDesktopAllowed(r) {
		http.Error(w, "仅支持在本机桌面窗口一键连接本机 Orca 客户端；远程访问请使用「配对码 / 二维码」手动连接", http.StatusForbidden)
		return
	}
	var in struct {
		Workspace   string `json:"workspace"`
		ForceRepair bool   `json:"force_repair"`
	}
	if !readJSON(w, r, &in) {
		return
	}

	s.orca.opMu.Lock()
	defer s.orca.opMu.Unlock()

	s.orca.mu.Lock()
	if !s.orca.lastOpenAt.IsZero() && time.Since(s.orca.lastOpenAt) < orcaOpenMinGap {
		s.orca.mu.Unlock()
		http.Error(w, "正在打开本机 Orca 客户端，请稍候…", http.StatusTooManyRequests)
		return
	}
	s.orca.lastOpenAt = time.Now()
	s.orca.mu.Unlock()

	inst := s.detectLocalOrca()
	if !inst.Installed || inst.CLIPath == "" {
		http.Error(w, "本机未检测到 Orca 桌面客户端，请先安装官方 Orca Desktop（https://orca.so）后重试，或点击「配对码」在远程设备上连接", http.StatusConflict)
		return
	}

	cfg, st, err := s.ensureManagedOrcaRunning(r.Context(), false, in.Workspace)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	addr, err := s.orcaPairAddress(r.Context(), &cfg, st, false)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	endpoint := "ws://" + addr
	client := s.localOrcaClient(inst)

	existing, findErr := client.FindEnvironmentByEndpoint(r.Context(), endpoint)
	if findErr != nil {
		http.Error(w, fmt.Sprintf("无法读取本机 Orca 已保存服务器列表: %v", findErr), http.StatusBadGateway)
		return
	}

	newlyPaired := false
	envID := ""
	envName := cfg.ServerName
	if existing != nil && !in.ForceRepair {
		envID = existing.ID
		envName = existing.Name
		if cfg.PairedEnvID != envID {
			cfg.PairedEnvID = envID
			s.orca.mu.Lock()
			_ = s.saveOrcaConfigLocked(cfg)
			s.orca.mu.Unlock()
		}
	} else {
		var pairRes struct {
			Available  bool   `json:"available"`
			PairingURL string `json:"pairing_url"`
			Endpoint   string `json:"endpoint"`
		}
		pairCtx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		pairErr := s.runAgentRuntime(pairCtx, "orca-pair", map[string]any{
			"mobile":  false,
			"rotate":  in.ForceRepair,
			"address": addr,
		}, &pairRes)
		cancel()
		if pairErr != nil || !pairRes.Available || pairRes.PairingURL == "" {
			if pairErr == nil {
				pairErr = errors.New("客机 Orca Server 未返回有效配对链接")
			}
			http.Error(w, fmt.Sprintf("生成 Orca 配对码失败: %v", pairErr), http.StatusBadGateway)
			return
		}
		// Orca 在服务端接受配对后更新同一服务器的已有记录。
		added, addErr := client.AddEnvironment(r.Context(), cfg.ServerName, pairRes.PairingURL)
		if addErr != nil {
			http.Error(w, fmt.Sprintf("自动配对本机 Orca 客户端失败: %v", addErr), http.StatusBadGateway)
			return
		}
		newlyPaired = true
		envID = added.ID
		if added.Name != "" {
			envName = added.Name
		}
		if envID != "" {
			priorID := cfg.PairedEnvID
			cfg.PairedEnvID = envID
			s.orca.mu.Lock()
			saveErr := s.saveOrcaConfigLocked(cfg)
			s.orca.mu.Unlock()
			if saveErr != nil {
				http.Error(w, saveErr.Error(), http.StatusInternalServerError)
				return
			}
			if existing == nil && priorID != "" && priorID != envID {
				_ = client.RemoveEnvironment(r.Context(), priorID)
			}
		}
	}

	if err := client.OpenDesktop(r.Context()); err != nil {
		http.Error(w, fmt.Sprintf("已配对服务器「%s」，但自动拉起本机 Orca 窗口失败: %v", envName, err), http.StatusBadGateway)
		return
	}

	var guestWorkspace string
	if in.Workspace != "" {
		guestWorkspace = s.cliWorkspace(in.Workspace)
	}
	jsonReply(w, map[string]any{
		"opened":           true,
		"paired":           true,
		"newly_paired":     newlyPaired,
		"environment_id":   envID,
		"environment_name": envName,
		"endpoint":         endpoint,
		"tunnel_port":      cfg.effectiveTunnelPort(),
		"guest_workspace":  guestWorkspace,
	})
}

func orcaPrivateAddress(cfg orcaConfig, st orcaGuestStatus) (string, error) {
	ip, err := netip.ParseAddr(st.TailscaleIP)
	if err != nil || !netip.MustParsePrefix("100.64.0.0/10").Contains(ip) ||
		!st.Running || st.BindMode != "tailscale" || st.BindIP != st.TailscaleIP || st.Port != cfg.GuestPort {
		return "", errors.New("Orca 尚未在客机私网地址监听，请检查 Tailscale 连接并更新环境组件")
	}
	return fmt.Sprintf("%s:%d", ip, cfg.GuestPort), nil
}

func (s *Server) orcaPairAddress(ctx context.Context, cfg *orcaConfig, st orcaGuestStatus, mobile bool) (string, error) {
	if cfg.BindMode == "tailscale" {
		return orcaPrivateAddress(*cfg, st)
	}
	if mobile {
		return "", errors.New("手机配对需要先在「设置 → 集成 → Orca Server → 高级设置」选择「Tailscale 私有网络」，并让手机加入同一私网")
	}
	tun, err := s.ensureRememberedOrcaTunnel(ctx, cfg)
	if err != nil {
		return "", err
	}
	return tun.authority, nil
}

func (s *Server) orcaPairHTTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Mobile  bool   `json:"mobile"`
		Rotate  bool   `json:"rotate"`
		Address string `json:"address"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	s.orca.opMu.Lock()
	defer s.orca.opMu.Unlock()

	cfg, st, err := s.ensureManagedOrcaRunning(r.Context(), false, s.workspace())
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}

	addr := strings.TrimSpace(in.Address)
	if addr == "" || cfg.BindMode == "tailscale" {
		requested := addr
		addr, err = s.orcaPairAddress(r.Context(), &cfg, st, in.Mobile)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		if requested != "" && requested != addr {
			http.Error(w, "私网模式请使用当前客机的 Tailscale 地址", http.StatusConflict)
			return
		}
	} else if strings.HasPrefix(addr, "127.0.0.1:") || strings.HasPrefix(addr, "localhost:") {
		if _, tunErr := s.ensureRememberedOrcaTunnel(r.Context(), &cfg); tunErr != nil {
			http.Error(w, tunErr.Error(), http.StatusBadGateway)
			return
		}
	}

	var pairRes map[string]any
	pairCtx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	err = s.runAgentRuntime(pairCtx, "orca-pair", map[string]any{
		"mobile":  in.Mobile,
		"rotate":  in.Rotate,
		"address": addr,
	}, &pairRes)
	cancel()
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	jsonReply(w, pairRes)
}

func (s *Server) orcaSyncProjectsHTTP(w http.ResponseWriter, r *http.Request) {
	s.orca.opMu.Lock()
	defer s.orca.opMu.Unlock()
	if _, _, err := s.ensureManagedOrcaRunning(r.Context(), false, s.workspace()); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	projects := s.orcaProjectGuestPaths()
	var res map[string]any
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	err := s.runAgentRuntime(ctx, "orca-sync-repos", map[string]any{"projects": projects}, &res)
	cancel()
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if res == nil {
		res = map[string]any{}
	}
	res["total"] = len(projects)
	jsonReply(w, res)
}

func (s *Server) orcaActionHTTP(w http.ResponseWriter, r *http.Request) {
	action := strings.TrimSpace(r.PathValue("action"))
	s.orca.opMu.Lock()
	defer s.orca.opMu.Unlock()
	switch action {
	case "register_codex_account":
		s.registerOrcaCodexHTTP(w, r)
	case "start", "restart":
		cfg, _, err := s.ensureManagedOrcaRunning(r.Context(), action == "restart", s.workspace())
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		if action == "restart" {
			s.closeOrcaTunnel()
		}
		if s.orcaLocalDesktopAllowed(r) && cfg.BindMode == "loopback" {
			if _, err := s.ensureRememberedOrcaTunnel(r.Context(), &cfg); err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
		}
		payload, err := s.orcaStatusPayload(r, false)
		if err != nil {
			requestError(w, err)
			return
		}
		jsonReply(w, payload)
	case "stop":
		s.closeOrcaTunnel()
		s.orca.mu.Lock()
		cfg, _ := s.loadOrcaConfigLocked()
		s.orca.mu.Unlock()
		if err := s.stopManagedOrca(r.Context(), cfg.GuestPort, "orca-stop"); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		payload, err := s.orcaStatusPayload(r, true)
		if err != nil {
			requestError(w, err)
			return
		}
		jsonReply(w, payload)
	case "reset-identity":
		s.closeOrcaTunnel()
		s.orca.mu.Lock()
		cfg, _ := s.loadOrcaConfigLocked()
		s.orca.mu.Unlock()
		if err := s.stopManagedOrca(r.Context(), cfg.GuestPort, "orca-reset-identity"); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		s.orca.mu.Lock()
		if cfg, err := s.loadOrcaConfigLocked(); err == nil {
			cfg.PairedEnvID = ""
			_ = s.saveOrcaConfigLocked(cfg)
		}
		s.orca.mu.Unlock()
		payload, err := s.orcaStatusPayload(r, true)
		if err != nil {
			requestError(w, err)
			return
		}
		jsonReply(w, payload)
	default:
		http.NotFound(w, r)
	}
}
