import React, { Suspense, lazy, useEffect, useRef, useState } from "react";
import { Download, ExternalLink, FolderSync, KeyRound, QrCode, RefreshCw, SlidersHorizontal, TerminalSquare, Trash2, Zap } from "lucide-react";
import { api } from "./api";
import { InlineSelect } from "./inline-select";
import GuestOrcaRecovery from "./guest-orca-recovery";
import { directAvailable, managedSupported, versionLabel } from "./integration-state.mjs";
import { AccountBindings, ActionButton, Advanced, Choice, IntegrationCard, ServiceButtons, Toggle, useCardActions } from "./integration-card";
import { useServiceAccounts } from "./use-service-accounts";
import "./integrations-settings.css";

const ExternalSessionRestore = lazy(() => import("./external_session_restore.jsx"));

const portProblem = (port) => !Number.isInteger(port) || port < 1024 || port > 65535;

function useDirty(onDirty, dirty) {
  useEffect(() => { onDirty(dirty); }, [dirty, onDirty]);
  useEffect(() => () => onDirty(false), [onDirty]);
}

// The state word on a card's row.
const serviceState = (store, running, supported) => !store.enabled ? ""
  : store.mode === "external" ? (store.external_url ? "外部实例" : "待填写地址")
  : !supported ? "需要外部实例"
  : running ? "运行中" : store.installed ? "已安装" : "未安装";

function Routing({ workspace }) {
  const [agent, setAgent] = useState("claude");
  const [route, setRoute] = useState(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const change = async (action) => {
    setBusy(true);
    setError("");
    try {
      setRoute(await api("/magpie/route", { agent, workspace, action, review: route?.review || "" }));
    } catch (failure) {
      setRoute(null);
      setError(failure.message);
    } finally { setBusy(false); }
  };
  const labels = { magpie: "由 Magpie 路由", native: "使用显式原生配置", cage: "由 Super Cage 调度", unknown: "归属待确认", unsupported: "此启动方式不支持检测" };
  return <div className="integration-field">
    <span className="integration-label">当前项目的路由归属</span>
    <div className="integration-actions">
      <InlineSelect aria-label="检查 Agent 路由" value={agent} disabled={busy} onValueChange={(next) => { setAgent(next); setRoute(null); setError(""); }}>
        <option value="claude">Claude Code</option>
        <option value="codex">Codex</option>
      </InlineSelect>
      <button type="button" disabled={busy} onClick={() => void change("status")}>检查启动配置</button>
      {route?.state === "unknown" && route.review && <>
        <button type="button" disabled={busy} onClick={() => void change("magpie")}>交由 Magpie</button>
        <button type="button" disabled={busy} onClick={() => void change("cage")}>由 Super Cage 调度</button>
      </>}
      {route?.saved && <button type="button" disabled={busy} onClick={() => void change("revoke")}>撤销确认</button>}
    </div>
    {route && <small role="status">{route.scope && route.scope + "："}{labels[route.state]}{route.confirmed ? "（已确认）" : ""}{route.legacy && "。已识别旧标记，它不会关闭全局调度。"}</small>}
    {error && <small role="status">{error}</small>}
    <small>其他启动配置在目标终端运行 <code>cage-agent route status</code> 检查。固定账号和现有会话不受影响。</small>
  </div>;
}

const web = {
  t3code: { name: "T3 Code", label: "T3 Code 可选集成", summary: "可视化的多 Agent 编排界面，使用这里登记的账号",
    port: 13773, portLabel: "客机服务端口", portSaved: "服务端口已保存", urlLabel: "外部 T3 Code 地址", example: "https://t3.example.com" },
  magpie: { name: "Magpie", label: "Magpie 模型路由与本地网关", summary: "切换各 Agent CLI 的模型与供应商，带本地网关",
    port: 3430, portLabel: "Magpie Web 端口", portSaved: "Web 服务端口已保存", urlLabel: "外部 Magpie 网页地址", example: "https://magpie.example.com" },
};

// T3 Code and Magpie: a web UI, installed in the guest or already running elsewhere.
function WebCard({ id, store, agents, status, onConfirm, onOpen, onOpenTUI, onDirty, open, onToggleOpen }) {
  const { name, label, summary, port: defaultPort, portLabel, portSaved, urlLabel, example } = web[id];
  const magpie = id === "magpie";
  const actions = useCardActions(store, status, id);
  const { run, busy, setError } = actions;
  const supported = managedSupported(store, status);
  const direct = directAvailable(store);
  const saved = { mode: supported ? store.mode : "external", url: store.external_url, port: String(store.port || defaultPort) };
  const [draft, setDraft] = useState({});
  const [enabling, setEnabling] = useState(false);
  const [channel, setChannel] = useState("npm");
  const [bindingChanged, setBindingChanged] = useState(false);
  const urlInput = useRef(null);
  const mode = supported ? draft.mode ?? saved.mode : "external";
  const url = draft.url ?? saved.url;
  const port = draft.port ?? saved.port;
  const edit = (key, value) => setDraft((previous) => ({ ...previous, [key]: value === saved[key] ? undefined : value }));
  const discard = () => { setDraft({}); setEnabling(false); setError(""); };
  useDirty(onDirty, enabling || mode !== saved.mode || url !== saved.url || port !== saved.port);
  useEffect(() => { if (store.enabled) setEnabling(false); }, [store.enabled]);
  const service = useServiceAccounts(agents, store.account_bindings, { available: open && !magpie && Boolean(store.data) && supported && mode === "managed", service: "t3code" });

  const managed = supported && store.enabled && store.mode === "managed";
  const running = store.running && store.mode === "managed";
  const guest = Boolean(status.vm_running), ready = Boolean(status.ready);
  const launchable = store.enabled && (store.mode === "external" ? Boolean(store.external_url) : supported && guest && store.installed);
  const toWorkbench = !direct || store.open_mode !== "direct";
  // Saving some T3 Code settings ends the instance running in the guest; Magpie's says so afterwards.
  const interrupt = async () => magpie || !running || onConfirm({
    title: "保存设置并停止托管 T3 Code？", body: "保存后会停止当前托管实例。请先保存会话中的工作。", confirm: "保存设置" });
  const stoppedNote = (text) => magpie && running ? text + "，原运行中的 Magpie 已停止" : text;
  const focusURL = () => requestAnimationFrame(() => urlInput.current?.focus());

  const saveURL = async () => {
    const enabled = store.enabled || enabling;
    if (!url.trim() && enabled) { setError(`请填写${urlLabel}，例如 ${example}。`); focusURL(); return; }
    if (store.mode !== "external" && !(await interrupt())) return;
    await run("url", async () => {
      const result = await store.saveConfig({ mode: "external", external_url: url.trim(), ...(enabled ? { enabled: true } : {}) });
      setDraft({});
      setEnabling(false);
      return result;
    }, enabled ? "外部地址已保存并接入" : "外部地址已保存");
  };
  const toggle = async (checked) => {
    setError("");
    if (!checked) {
      setEnabling(false);
      if (store.enabled && await interrupt()) await run("toggle", () => store.saveConfig({ enabled: false }));
    } else if (mode === "managed") {
      if (await run("toggle", () => store.saveConfig({ enabled: true, mode: "managed" }))) onToggleOpen(true);
    } else if (url.trim()) {
      await run("toggle", async () => {
        const result = await store.saveConfig({ enabled: true, mode: "external", external_url: url.trim() });
        setDraft({});
        return result;
      }, "外部地址已保存并接入");
    } else {
      setEnabling(true);
      edit("mode", "external");
      onToggleOpen(true);
      focusURL();
    }
  };
  const chooseMode = async (next) => {
    setError("");
    edit("mode", next);
    if (next === "external") focusURL();
    else if (store.mode !== "managed" || enabling) {
      if (await run("mode", () => store.saveConfig({ mode: "managed", ...(enabling ? { enabled: true } : {}) }), "已改为在客机内运行")) setEnabling(false);
      else edit("mode", saved.mode);
    }
  };
  const savePort = async (event) => {
    event.preventDefault();
    const value = Number(port);
    if (portProblem(value)) return setError("端口须为 1024 到 65535 之间的整数。");
    if (magpie && value === store.gateway_port) return setError(`Web 端口不能与本地网关端口（${store.gateway_port}）相同。`);
    if (!(await interrupt())) return;
    await run("port", async () => { const result = await store.saveConfig({ port: value }); edit("port", saved.port); return result; }, stoppedNote(portSaved));
  };
  const uninstall = async () => {
    if (await onConfirm({ title: "卸载 Magpie？", body: "将停止服务并删除客机中的 Magpie，恢复各 Agent CLI 的原始配置。你的数据和配置目录会保留。", confirm: "确认卸载" }))
      await run("uninstall", () => store.uninstall());
  };
  const bind = (agent, value) => run("binding", async () => {
    const result = await store.saveConfig({ account_bindings: { ...store.account_bindings, [agent]: value } });
    if (running) setBindingChanged(true);
    return result;
  }, "账号绑定已保存");
  const install = <ActionButton actions={actions} tag="install" icon={Download} className={store.installed ? "" : "primary"}
    disabled={!store.enabled || !ready} onClick={() => void run("install", () => magpie ? store.install() : store.install(channel))}>
    {store.installed ? "更新或重装" : "安装 " + name}
  </ActionButton>;

  return (
    <IntegrationCard id={id} label={label} name={name} summary={summary} state={enabling ? "待填写地址" : serviceState(store, running, supported)}
      running={running || (store.enabled && store.mode === "external" && Boolean(store.external_url))}
      switchLabel={`启用 ${name} 集成`} checked={store.enabled || enabling} onToggle={toggle}
      store={store} actions={actions} open={open} onOpen={() => onToggleOpen(!open)}>
      {store.data && <>
        {(launchable || managed) && <div className="integration-actions">
          {launchable && <>
            <ActionButton actions={actions} tag="open" icon={ExternalLink} className="primary" disabled={toWorkbench && !ready}
              onClick={() => void run("open", () => onOpen())}>打开 {name}</ActionButton>
            {direct && <ActionButton actions={actions} tag="direct" icon={Zap} onClick={() => void run("direct", () => onOpen("direct"))}>在独立窗口打开</ActionButton>}
            <ActionButton actions={actions} tag="settings" icon={SlidersHorizontal} disabled={(!magpie || toWorkbench) && !ready} onClick={() => void run("settings", () => onOpen("", "settings"))}>{name} 官方设置</ActionButton>
          </>}
          {managed && !store.installed && install}
          {managed && store.installed && <>
            {magpie && <ActionButton actions={actions} tag="tui" icon={TerminalSquare} disabled={!guest} onClick={() => void run("tui", () => onOpenTUI())}>打开 Magpie TUI</ActionButton>}
            <ServiceButtons actions={actions} running={running} disabled={!guest} name={name} store={store} onRestarted={() => setBindingChanged(false)}
              startLabel={store.data.restore_pending && !running ? "用原账号启动" : undefined} />
            {store.data.restore_pending && !running && <>
              <button type="button" disabled={!guest || busy} onClick={() => void run("restart", () => store.restart(), "T3 Code 已按最新绑定启动")}>用最新账号启动</button>
              <button type="button" disabled={busy} onClick={() => void run("stop", () => store.stop(), "T3 Code 恢复已取消")}>取消恢复</button>
            </>}
          </>}
        </div>}
        {bindingChanged && <p className="integration-note">重启服务后使用新的账号绑定。</p>}
        {!supported && <p className="integration-note">当前客机不能内置运行 {name}，可以接入已有实例。</p>}
        {mode === "external" && <form className="integration-form" onSubmit={(event) => { event.preventDefault(); void saveURL(); }}>
          <label>{urlLabel}
            <input ref={urlInput} type="url" value={url} disabled={busy} placeholder={example} spellCheck="false" onChange={(event) => edit("url", event.target.value)} />
          </label>
          {(enabling || url !== saved.url || mode !== saved.mode) && <button type="button" disabled={busy} onClick={discard}>放弃修改</button>}
          <button type="submit" className="primary" disabled={busy || (!enabling && store.mode === "external" && url === saved.url)}>
            {store.enabled || enabling ? "保存地址并接入" : "保存外部地址"}
          </button>
          <small>本机回环地址可以用 HTTP，其他地址须使用 HTTPS。</small>
        </form>}
        <Advanced>
          <Choice label="运行方式" value={mode} disabled={busy} onChange={(next) => void chooseMode(next)}
            options={[["managed", "客机内置托管", { disabled: busy || !supported }], ["external", "接入已有实例"]]} />
          {/* Only a window that can open the page directly has this choice. */}
          {direct && <label>默认打开方式
            <InlineSelect aria-label={name + " 默认打开方式"} value={store.open_mode} disabled={busy}
              onValueChange={(open_mode) => void run("open-mode", () => store.saveConfig({ open_mode }), "默认打开方式已保存")}>
              <option value="workbench">在工作台中</option>
              <option value="direct">独立窗口</option>
            </InlineSelect>
          </label>}
          {mode === "managed" && <form className="integration-form" onSubmit={savePort} noValidate>
            <label>{portLabel}
              <input type="number" min={1024} max={65535} value={port} disabled={busy} onChange={(event) => edit("port", event.target.value)} />
            </label>
            {port !== saved.port && <button type="button" disabled={busy} onClick={() => { edit("port", saved.port); setError(""); }}>放弃修改</button>}
            <button type="submit" disabled={busy || port === saved.port}>保存端口</button>
            {magpie && <small>本地网关 <code>{store.gateway_url || "http://127.0.0.1:" + store.gateway_port}</code>{store.gateway_running ? "，运行中" : ""}</small>}
          </form>}
          <Toggle title="隐藏浏览器栏" hint={`打开 ${name} 时收起标签栏和地址栏，随时可以展开。`} checked={store.focus_chrome} disabled={busy}
            onChange={(event) => { const focus_chrome = event.target.checked; void run("chrome", () => store.saveConfig({ focus_chrome })); }} />
          {magpie && mode === "managed" && <Toggle title="仅网关模式" hint="只显示模型路由与网关控制台。" checked={store.gateway_only} disabled={busy}
            onChange={(event) => { const gateway_only = event.target.checked; void run("gateway", () => store.saveConfig({ gateway_only }), stoppedNote("仅网关模式设置已保存")); }} />}
          {magpie && supported && ready && store.enabled && <Routing key={status.workspace || ""} workspace={status.workspace || ""} />}
          {!magpie && supported && mode === "managed" && <AccountBindings service={service} bindings={store.account_bindings} active={store.active_bindings}
            disabled={busy} onChange={(agent, value) => void bind(agent, value)} optionLabel={(agent) => agent + " 的 T3 Code 账号绑定"} />}
          {/* Magpie can be removed while it is switched off. */}
          {(managed || (magpie && supported && store.installed)) && <div className="integration-actions">
            {!magpie && <InlineSelect aria-label="T3 Code 官方安装渠道" value={channel} disabled={busy} onValueChange={setChannel}>
              <option value="npm">npm 官方包</option>
              <option value="script">官方脚本</option>
            </InlineSelect>}
            {managed && store.installed && install}
            {magpie && store.installed && <ActionButton actions={actions} tag="uninstall" icon={Trash2} className="danger" disabled={!ready} onClick={() => void uninstall()}>卸载 Magpie</ActionButton>}
          </div>}
        </Advanced>
      </>}
    </IntegrationCard>
  );
}

const bridgeText = (bridge, accounts) => {
  const profile = accounts.find((account) => account.id === bridge?.account_id);
  return {
    linked: `Orca 与 Super Cage 使用同一账号${profile ? "：" + (profile.label || profile.email) : ""}。`,
    observing: "正在核对 Orca 与 Super Cage 的 Codex 账号。",
    unmatched: "Orca 当前账号还没有对应的 Super Cage 账号。请在下方登记，或在两侧选择相同的 ChatGPT 账号和工作区。",
    unavailable: "暂时无法读取客机 Orca 的账号状态。",
  }[bridge?.state];
};

function OrcaCard({ store, agents, status, onConfirm, onOpen, onShowPair, onDirty, open, onToggleOpen }) {
  const actions = useCardActions(store, status, "orca");
  const { run, busy, setError, setNotice } = actions;
  const supported = managedSupported(store, status);
  const saved = { name: store.server_name, guest: String(store.guest_port), host: store.host_tunnel_port ? String(store.host_tunnel_port) : "", memory: store.terminal_memory_max };
  const [draft, setDraft] = useState({});
  const [bindingChanged, setBindingChanged] = useState(false);
  const [registration, setRegistration] = useState("");
  const form = Object.fromEntries(Object.keys(saved).map((key) => [key, draft[key] ?? saved[key]]));
  const changed = (key) => form[key] !== saved[key];
  const dirty = Object.keys(saved).some(changed);
  const edit = (key) => (event) => { const { value } = event.target; setDraft((previous) => ({ ...previous, [key]: value === saved[key] ? undefined : value })); };
  useDirty(onDirty, dirty);
  const service = useServiceAccounts(agents, store.account_bindings, { available: open && Boolean(store.data) && supported, service: "orca" });
  const guest = Boolean(status.vm_running), ready = guest && Boolean(status.ready);
  const desktop = store.local_desktop?.version;
  const mismatch = desktop && store.version && desktop !== store.version;

  const interrupt = async () => !store.running || onConfirm({ title: "保存设置并断开 Orca 连接？", body: "地址变更或关闭接入会断开当前 Orca 连接。保存后可以重新启动服务或配对。", confirm: "保存设置" });
  const save = async (event) => {
    event.preventDefault();
    if (busy || !dirty) return;
    const guest_port = Number(form.guest), host_tunnel_port = form.host.trim() ? Number(form.host) : 0;
    if (portProblem(guest_port)) return setError("客机端口须为 1024 到 65535 之间的整数");
    if (host_tunnel_port && portProblem(host_tunnel_port)) return setError("本机隧道端口须留空或为 1024 到 65535 之间的整数");
    if ((guest_port !== store.guest_port || host_tunnel_port !== store.host_tunnel_port) && !(await interrupt())) return;
    if (await run("save", () => store.saveConfig({
      ...(changed("name") ? { server_name: form.name.trim() } : {}),
      ...(changed("guest") ? { guest_port } : {}),
      ...(changed("host") ? { host_tunnel_port } : {}),
      ...(changed("memory") ? { terminal_memory_max: form.memory.trim().toUpperCase() } : {}),
    }), "Orca Server 设置已保存")) setDraft({});
  };
  const toggle = async (checked) => {
    if (!checked && !(await interrupt())) return;
    if (await run("toggle", () => store.saveConfig({ enabled: checked })) && checked) onToggleOpen(true);
  };
  const listen = async (bind_mode) => {
    if (bind_mode !== store.bind_mode && await interrupt()) await run("bind", () => store.saveConfig({ bind_mode }), "监听模式已保存");
  };
  const bind = (agent, value) => run("binding", async () => {
    const result = await store.saveConfig({ account_bindings: { ...store.account_bindings, [agent]: value } });
    if (store.running) setBindingChanged(true);
    return result;
  }, "账号绑定已保存");
  const launch = () => run("open", async () => {
    const result = await onOpen();
    if (result?.newly_paired) setNotice(`已配对并打开本机 Orca（${result.environment_name || store.server_name}）`);
    else if (result?.opened) setNotice("已打开本机 Orca");
    return result;
  });
  const registrable = (service.accounts.codex || []).filter((account) => account.nativeCodex && account.status === "ready");
  const chosen = registrable.find((account) => account.id === registration);
  const register = async () => {
    const name = chosen.label || chosen.email || chosen.id;
    if (await onConfirm({ title: `将「${name}」登记到客机 Orca？`, body: "Orca 将在这台客机的当前系统用户下保存一份 Codex 登录资料。登记完成后，可在 Orca 的账号菜单中选择它。", confirm: "登记账号" }))
      await run("register", () => store.registerCodexAccount(chosen.id), `「${name}」已登记到 Orca。`);
  };
  const confirmed = async (question, tag, action, done) => { if (await onConfirm(question)) await run(tag, action, done); };

  return (
    <IntegrationCard id="orca" label="Orca Server 可选服务端接入" name="Orca Server" summary="让本机或手机上的 Orca 连接这个环境"
      state={[serviceState(store, store.running, supported), store.enabled && store.version && versionLabel(store.version)].filter(Boolean).join(" · ")} running={store.running}
      switchLabel="启用 Orca Server 服务端接入" checked={store.enabled} switchDisabled={!supported && !store.enabled} onToggle={toggle}
      store={store} actions={actions} open={open} onOpen={() => onToggleOpen(!open)}>
      {!supported && <p className="integration-note">Windows 原生客机暂不支持托管 Orca Server。</p>}
      {supported && store.data && <>
        {store.enabled && <div className="integration-actions">
          {!store.installed ? <ActionButton actions={actions} tag="install" icon={Download} className="primary" disabled={!ready} onClick={() => void run("install", () => store.install())}>
            {store.is_macos_guest ? "检测客机 Orca.app" : "安装 Orca Server" + (desktop ? " " + versionLabel(desktop) : "")}
          </ActionButton> : <>
            {store.can_auto_pair && <ActionButton actions={actions} tag="open" icon={ExternalLink} className="primary" disabled={!ready} onClick={() => void launch()}>
              {store.paired ? "在 Orca 中打开" : "配对并在 Orca 中打开"}</ActionButton>}
            <button type="button" className={store.can_auto_pair ? "" : "primary"} disabled={busy || !ready} onClick={onShowPair}><QrCode size={14} />配对码</button>
            <ServiceButtons actions={actions} running={store.running} disabled={!guest} name="Orca Server" store={store} onRestarted={() => setBindingChanged(false)} />
          </>}
        </div>}
        {bindingChanged && <p className="integration-note">重启服务后使用新的账号绑定。</p>}
        {store.enabled && !store.can_auto_pair && !store.local_desktop?.installed &&
          <p className="integration-note">本机没有 Orca 客户端。可以从 <code>{store.download_url}</code> 安装，或用配对码在其他设备上连接。</p>}
        {mismatch && <p className="integration-note">本机 Orca 是 {versionLabel(desktop)}，与客机版本不同，建议在高级设置中更新服务端。</p>}
        <Advanced>
          <Choice label="监听范围" role="radio" value={store.bind_mode === "tailscale" ? "tailscale" : "loopback"} disabled={busy} onChange={(next) => void listen(next)}
            options={[["loopback", "仅本机回环隧道"], ["tailscale", "Tailscale 私有网络" + (store.tailscale_ip ? `（${store.tailscale_ip}）` : "")]]} />
          <form className="integration-form integration-form--grid" onSubmit={save} noValidate>
            <label>服务器名称<input type="text" value={form.name} onChange={edit("name")} placeholder="Super Cage" maxLength={64} disabled={busy} /></label>
            <label>客机服务端口<input type="number" min={1024} max={65535} value={form.guest} onChange={edit("guest")} disabled={busy} /></label>
            <label>本机固定隧道端口<input type="number" min={1024} max={65535} value={form.host} onChange={edit("host")} disabled={busy}
              placeholder={"自动分配" + (!store.host_tunnel_port && store.tunnel_port ? `（${store.tunnel_port}）` : "")} /></label>
            <label>单终端内存上限<input type="text" value={form.memory} onChange={edit("memory")} placeholder="不限，例如 2G" disabled={busy} /></label>
            <div className="integration-actions">
              <button type="submit" disabled={busy || !dirty}>保存</button>
              {dirty && <button type="button" disabled={busy} onClick={() => { setDraft({}); setError(""); setNotice(""); }}>放弃修改</button>}
            </div>
          </form>
          <Toggle title="自动同步 Cage 项目到 Orca" hint="打开 Orca 时，把已授权的项目加入它的侧栏。" checked={store.auto_sync_projects} disabled={busy}
            onChange={(event) => { const auto_sync_projects = event.target.checked; void run("autosync", () => store.saveConfig({ auto_sync_projects }), auto_sync_projects ? "已开启自动同步项目" : "已关闭自动同步项目"); }} />
          <AccountBindings service={service} bindings={store.account_bindings} active={store.active_bindings} disabled={busy}
            onChange={(agent, value) => void bind(agent, value)} optionLabel={(agent) => agent + " 账号绑定"}
            note={(agent, value, accounts) => { const text = agent === "codex" && value === "auto" && bridgeText(store.data.codex_bridge, accounts); return text ? <small role="status">{text}</small> : null; }} />
          {store.data.codex_registration_supported && registrable.length > 0 && <div className="integration-form">
            <label>登记 Codex 账号到 Orca
              <InlineSelect aria-label="登记 Codex 账号到 Orca" value={chosen?.id || ""} onValueChange={setRegistration} disabled={busy}>
                <option value="" disabled>选择账号</option>
                {registrable.map((account) => <option key={account.id} value={account.id}>{account.label || account.email || account.id}</option>)}
              </InlineSelect>
            </label>
            <button type="button" disabled={busy || !chosen || !guest} onClick={() => void register()}>登记到 Orca</button>
          </div>}
          {store.enabled && store.installed && <div className="integration-actions">
            <ActionButton actions={actions} tag="sync" icon={FolderSync} disabled={!ready} onClick={() => void run("sync", async () => {
              const result = await store.syncProjects();
              const added = result?.added?.length || 0;
              setNotice(added ? `已将 ${added} 个新授权项目同步到 Orca` : `全部 ${result?.total || 0} 个授权项目已在 Orca 中`);
              return result;
            })}>同步项目</ActionButton>
            {!store.is_macos_guest && <ActionButton actions={actions} tag="update" icon={RefreshCw} disabled={!ready} onClick={() => void run("update", () => store.install())}>
              {mismatch ? "更新到 " + versionLabel(desktop) : "更新服务端"}</ActionButton>}
            {store.can_auto_pair && <ActionButton actions={actions} tag="repair" icon={RefreshCw} disabled={!ready} onClick={() => void confirmed(
              { title: "重新配对本机 Orca？", body: "原有的本机 Orca 连接将被替换，新连接会使用当前保存的服务器名称。", confirm: "重新配对" },
              "repair", () => store.open({ force_repair: true }), "已重新配对本机 Orca")}>重新配对本机 Orca</ActionButton>}
            <ActionButton actions={actions} tag="reset" icon={KeyRound} className="danger" disabled={!guest} onClick={() => void confirmed(
              { title: "重置 Orca Server 配对身份？", body: "将生成新的服务端身份，所有已配对的电脑和手机都需要重新配对。", confirm: "确认重置身份" },
              "reset", () => store.resetIdentity(), "已重置 Orca 配对身份")}>重置配对身份</ActionButton>
            {!store.is_macos_guest && <ActionButton actions={actions} tag="uninstall" icon={Trash2} className="danger" disabled={!guest} onClick={() => void confirmed(
              { title: "卸载客机中的 Orca Server？", body: "将停止服务并删除程序文件，会话、工作区记录与配置会保留。", confirm: "确认卸载" },
              "uninstall", () => store.uninstall())}>卸载 Orca Server</ActionButton>}
          </div>}
        </Advanced>
        {!store.is_macos_guest && <GuestOrcaRecovery ready={ready} />}
      </>}
    </IntegrationCard>
  );
}

// The Herdr TUI that Super Cage 0.1.21-0.1.23 installed, until it is removed.
function HerdrLegacy({ busy, onConfirm }) {
  const [legacy, setLegacy] = useState(null);
  const [error, setError] = useState("");
  const [removing, setRemoving] = useState(false);
  useEffect(() => {
    let live = true;
    api("/herdr/legacy").then((result) => { if (live) setLegacy(result); }).catch(() => {});
    return () => { live = false; };
  }, []);
  if (!legacy?.installed) return null;
  const panes = Number(legacy.panes) || 0;
  const remove = async () => {
    if (!(await onConfirm({ title: "卸载旧版 Herdr？", body: "将停止旧版 Herdr 服务并删除它的程序，~/.config/herdr 里的数据会保留。", confirm: "卸载旧版" }))) return;
    setRemoving(true);
    setError("");
    try { setLegacy(await api("/herdr/legacy/uninstall", {})); }
    catch (failure) { setError(failure.message); }
    finally { setRemoving(false); }
  };
  return <div className="integration-actions" role="status">
    <span>{!legacy.server_running ? "旧版 Herdr 还留在环境里" : "旧版 Herdr 仍在运行" + (panes ? `，里面有 ${panes} 个终端` : "")}</span>
    <button type="button" disabled={busy || removing || Boolean(legacy.busy)} onClick={() => void remove()}><Trash2 size={14} />卸载旧版</button>
    {legacy.busy && <small>先在旧版里关掉这些终端，才能卸载。</small>}
    {error && <small>{error}</small>}
  </div>;
}

function HerdrCard({ store, status, onConfirm, onOpen, open, onToggleOpen }) {
  const actions = useCardActions(store, status, "herdr");
  const { run, busy } = actions;
  const supported = managedSupported(store, status);
  const terminals = store.terminals_count;
  const guest = Boolean(status.vm_running), ready = Boolean(status.ready);
  const active = store.enabled && supported;
  // Stopping the core ends every program in it, also other Herdr clients'.
  const confirmEnding = (title, confirm) => onConfirm({ title, confirm,
    body: `Herdr 里还有 ${terminals} 个终端在运行（包括其他 Herdr 客户端打开的），继续会结束它们。` });
  const stop = async () => {
    if (!terminals || await confirmEnding("停止 Herdr 服务？", "停止服务")) await run("stop", () => store.stop(terminals > 0), "Herdr 已停止");
  };
  const uninstall = async () => {
    if (terminals ? await confirmEnding("卸载 Herdr？", "确认卸载") : await onConfirm({ title: "卸载 Herdr？",
      body: "将删除环境里的 herdr-core；终端记录和设置会保留，新终端恢复直连。", confirm: "确认卸载" }))
      await run("uninstall", () => store.uninstall(terminals > 0));
  };
  const install = <ActionButton actions={actions} tag="install" icon={Download} className={store.installed ? "" : "primary"} disabled={!ready}
    title="从 releases.herdr.dev 安装并核对 SHA-256；已有可用的 herdr-core 时直接沿用" onClick={() => void run("install", () => store.install(store.installed))}>
    {store.installed ? "检查更新" : "安装 Herdr"}</ActionButton>;
  return (
    <IntegrationCard id="herdr" label="Herdr 持久终端" name="Herdr" summary="关掉页面或断线后，终端里的程序继续运行"
      state={supported ? serviceState(store, store.server_running, true) : "当前客机暂不支持"} running={store.server_running}
      switchLabel="启用 Herdr" checked={store.enabled} switchDisabled={!supported && !store.enabled}
      onToggle={async (enabled) => { if (await run("toggle", () => store.saveConfig({ enabled })) && enabled) onToggleOpen(true); }}
      store={store} actions={actions} open={open} onOpen={() => onToggleOpen(!open)}>
      {!supported && <p className="integration-note">Herdr 需要 Linux 或 macOS 客机。</p>}
      {supported && store.data && <>
        {active && <div className="integration-actions">
          {!store.installed ? install : <>
            <ActionButton actions={actions} tag="open" icon={TerminalSquare} className="primary" disabled={!guest} onClick={() => void run("open", onOpen)}>打开 Herdr</ActionButton>
            <ServiceButtons actions={actions} running={store.server_running} disabled={!guest} name="Herdr" store={store} onStop={() => void stop()} />
          </>}
          {store.version && <small>{versionLabel(store.version)}</small>}
          {store.server_running && <small>{terminals} 个终端</small>}
        </div>}
        <Toggle title="新建终端都放进 Herdr" hint="账号登录终端仍然直连。" checked={store.takeover_terminals} disabled={busy}
          onChange={(event) => { const takeover_terminals = event.target.checked; void run("takeover", () => store.saveConfig({ takeover_terminals }), takeover_terminals ? "新终端会放进 Herdr" : "新终端恢复直连"); }} />
        {active && store.data.legacy_installed && <HerdrLegacy busy={busy} onConfirm={onConfirm} />}
        {active && store.installed && <Advanced>
          {store.binary_path && <small>程序位置 <code>{store.binary_path}</code></small>}
          <div className="integration-actions">
            {install}
            <ActionButton actions={actions} tag="uninstall" icon={Trash2} className="danger" disabled={!ready} onClick={() => void uninstall()}>卸载 Herdr</ActionButton>
          </div>
        </Advanced>}
      </>}
    </IntegrationCard>
  );
}

// Every optional tool on one page, each a row until opened. focus opens one.
export function IntegrationsSettings({ focus, agents, t3code, magpie, herdr, orca, status, onConfirm, onDirty,
  workspace, onOpenT3Code, onOpenMagpie, onOpenMagpieTUI, onOpenHerdr, onOpenOrca, onShowOrcaPair }) {
  const [opened, setOpened] = useState(() => ({ [focus]: true }));
  const [dirty, setDirty] = useState({});
  const [restoring, setRestoring] = useState(false);
  const markers = useRef({});
  const dirtyOf = (id) => markers.current[id] ||= (value) => setDirty((previous) => Boolean(previous[id]) === value ? previous : { ...previous, [id]: value });
  useDirty(onDirty, Object.values(dirty).some(Boolean));
  const page = useRef(null);
  useEffect(() => { if (focus) page.current?.querySelector(".integration-card.open")?.scrollIntoView({ block: "nearest" }); }, [focus]);
  const card = (id, store) => ({ store, status, onConfirm, onDirty: dirtyOf(id), open: Boolean(opened[id]),
    onToggleOpen: (value) => setOpened((previous) => ({ ...previous, [id]: value })) });
  return (
    <div className="integrations" ref={page}>
      <div className="section-title"><h3>集成</h3><p>按需启用，关闭时不占用资源。</p></div>
      {orca && <OrcaCard {...card("orca", orca)} agents={agents} onOpen={onOpenOrca} onShowPair={onShowOrcaPair} />}
      {t3code && <WebCard id="t3code" {...card("t3code", t3code)} agents={agents} onOpen={onOpenT3Code} />}
      {magpie && <WebCard id="magpie" {...card("magpie", magpie)} onOpen={onOpenMagpie} onOpenTUI={onOpenMagpieTUI} />}
      {herdr && <HerdrCard {...card("herdr", herdr)} onOpen={onOpenHerdr} />}
      <Advanced title="原应用会话恢复" onToggle={(event) => { if (event.currentTarget.open) setRestoring(true); }}>
        {restoring && <Suspense fallback={<p className="field-help">正在加载…</p>}><ExternalSessionRestore workspace={workspace} /></Suspense>}
      </Advanced>
    </div>
  );
}
