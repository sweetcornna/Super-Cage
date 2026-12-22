import { shortcut } from "./platform.mjs";
import React, { Suspense, lazy, useEffect, useMemo, useRef, useState } from "react";
import {
  Boxes,
  ChevronRight,
  CircleAlert,
  ExternalLink,
  FlaskConical,
  Folder,
  FolderOpen,
  Globe2,
  Home,
  KeyRound,
  Monitor,
  MonitorSmartphone,
  Network,
  PanelLeftClose,
  Plus,
  RefreshCw,
  Settings,
  Server,
  SquareTerminal,
  UsersRound,
} from "lucide-react";
import { EnvironmentShield } from "./environment-shield";
import { BrandMark } from "./brand";
import { projectName, readLocal } from "./workspace-state.mjs";
import { WorkspaceTabs } from "./workspace-tabs";
import { projectRows, sessionKey } from "./session-order.mjs";
import { mixedSessionRows } from "./session-provider.mjs";
import { AccountMenu } from "./account";
import { orphanLoginTerminals } from "./login-terminals.mjs";
import { useSSHNavigation } from "./remote-hosts";
import { GuestSystemIcon } from "./guest-system-icon";
import { getClientContext, isCloudWorkbench, isRemoteClient } from "./client-context.mjs";
import { AgentIcon } from "./agent-icon";
import { ProviderMark } from "./provider-mark";
import { directAvailable, managedSupported } from "./integration-state.mjs";

const VirtualMachines = lazy(() => import("./virtual-machines").then((module) => ({ default: module.VirtualMachines })));

const SESSION_PREVIEW_LIMIT = 5;
const MORE_KEY = "cage-sidebar-more";

// The collapse key of the sidebar's login-terminal group; no project path
// can equal it.
const LOGIN_GROUP = "\u0000login";

export function WorkspaceSidebar({
  workspace,
  guestSystem,
  projects,
  projectGroups = [],
  tabs,
  sessions = [],
  sessionError,
  sessionRefreshing,
  onSessionRefresh,
  onProjectRefresh,
  projectRefreshing,
  onSessionOpen,
  openingSession,
  sessionOpenError,
  onSessionArchive,
  onSessionPin,
  onSessionRename,
  saved,
  active,
  home,
  busy,
  ready,
  running,
  runtimeLabel,
  network,
  onHome,
  browserAvailable = true,
  editorAvailable = true,
  projectsAvailable = true,
  onOpenProject,
  onProjectSelect,
  onSelect,
  onClose,
  onRename,
  onPin,
  onSessionReorder,
  splitDrag,
  onNewTerminal,
  terminalMenuAt,
  onBrowser,
  onTailscale,
  tailscaleOpen,
  onAccounts,
  accountsOpen,
  accountsReadyCount = 0,
  agentsById = null,
  t3code = null,
  t3codeActive = false,
  onOpenT3Code,
  magpie = null,
  magpieActive = false,
  onOpenMagpie,
  herdr = null,
  herdrActive = false,
  onOpenHerdr,
  orca = null,
  onOpenOrca,
  onClaudeWeb,
  onClaudeDesktop,
  desktopOpen,
  onClaudeScience,
  claudeScienceOpen,
  onEditor,
  onSettings,
  onAccountConfirm,
  onAccountStatus,
  onSafety,
  onCollapse,
  updateAction,
}) {
  const ssh = useSSHNavigation();
  const [showVirtualMachines, setShowVirtualMachines] = useState(false);
  const [collapsed, setCollapsed] = useState({});
  const [allSessionsShown, setAllSessionsShown] = useState({});
  const sessionBaseline = useRef(new Map());
  const activeFolder = tabs.find((tab) => tab.id === active)?.workspace;
  const activeWorkspace = projectGroups.find(group => group.folders.includes(activeFolder))?.workspace || activeFolder;
  useEffect(() => {
    if (activeWorkspace)
      setCollapsed((previous) => ({ ...previous, [activeWorkspace]: false }));
  }, [active, activeWorkspace]);
  const byProject = useMemo(() => projectRows(projectGroups, sessions, tabs), [projectGroups, sessions, tabs]);
  const [more, setMore] = useState(() => readLocal(MORE_KEY, false));
  if (ssh?.expanded) return null;
  const healthy = ready && network.mode === "open";
  const toggleMore = () => {
    setMore(!more);
    try { localStorage.setItem(MORE_KEY, JSON.stringify(!more)); } catch { /* the choice lasts for this window */ }
  };
  const browserActive = !desktopOpen && !home && !t3codeActive && !magpieActive && tabs.some((tab) => tab.id === active && tab.kind !== "terminal");
  // A page opened in the workbench needs the browser; one opened directly only the environment.
  const webBlocked = (store) => (!running && store.mode === "managed") ||
    ((!directAvailable(store) || store.open_mode !== "direct") && (!ready || !browserAvailable));
  const integrations = [
    t3code?.enabled && { id: "t3code", name: "T3 Code", active: t3codeActive, running: t3code.running, open: onOpenT3Code, disabled: webBlocked(t3code),
      setup: t3code.mode === "external" ? !t3code.external_url : !t3code.installed || !managedSupported(t3code, { guest_system: guestSystem }) },
    magpie?.enabled && { id: "magpie", name: "Magpie", active: magpieActive, running: magpie.running, open: onOpenMagpie, disabled: webBlocked(magpie) },
    herdr?.enabled && { id: "herdr", name: "Herdr", active: herdrActive, running: herdr.server_running, open: onOpenHerdr, disabled: !running || !herdr.installed },
    orca?.enabled && { id: "orca", name: orca.installed ? "Orca" : "Orca Server", running: orca.running, open: onOpenOrca, disabled: !running, setup: !orca.installed },
  ].filter(Boolean);
  // Only a window on this computer manages the devices and terminals that reach it.
  const local = !isRemoteClient() && !isCloudWorkbench();
  // Folded under 更多; the one in use stays visible.
  const tools = [
    { name: "Claude Desktop", icon: Monitor, active: desktopOpen, onClick: onClaudeDesktop, disabled: !running || busy, title: "安装或打开 Claude Desktop" },
    { name: "Claude Science", icon: FlaskConical, active: claudeScienceOpen, onClick: onClaudeScience, disabled: !running, title: "安装或打开 Claude Science" },
    { name: "Tailscale", label: "打开 Tailscale", icon: Network, active: tailscaleOpen, onClick: onTailscale },
    getClientContext().virtual_machines && { name: "虚拟机", icon: Boxes, "aria-haspopup": "dialog", onClick: () => setShowVirtualMachines(true) },
    ssh && { name: "SSH", label: "SSH 主机", icon: Server, className: " ssh-navigation", onClick: ssh.open },
    local && { name: "设备", icon: MonitorSmartphone, onClick: () => onSettings("devices") },
    local && { name: "本机终端", icon: SquareTerminal, onClick: () => onSettings("local-terminal") },
  ].filter(Boolean);
  return (
    <aside className="workspace-sidebar" aria-label="项目与终端">
      <div className="sidebar-top">
        <span className="sidebar-brand">
          <BrandMark size={22} className="brand-logo" />
          <span className="wordmark">Super Cage</span>
        </span>
        <button
          className="icon-button"
          onClick={onCollapse}
          aria-label="收起侧栏"
          title="收起侧栏"
        >
          <PanelLeftClose size={17} />
        </button>
      </div>
      <nav className="sidebar-navigation" aria-label="主导航">
        <div className="sidebar-nav-group">
          <button className={"sidebar-link" + (home ? " selected" : "")} onClick={onHome}><Home size={17} />工作台</button>
          <div className={"sidebar-browser-row" + (browserActive ? " selected" : "")}>
            <button className="sidebar-link" onClick={onBrowser} disabled={!ready || busy || !browserAvailable} aria-label="打开浏览器" title="打开浏览器">
              <Globe2 size={17} />浏览器
            </button>
            <button className="icon-button sidebar-claude-shortcut" onClick={onClaudeWeb} disabled={!ready || busy || !browserAvailable} aria-label="claude.ai" title="打开 claude.ai">
              <ProviderMark provider="claude" size={18} decorative />
            </button>
          </div>
          <button className={"sidebar-link" + (accountsOpen ? " selected" : "")} onClick={onAccounts} aria-current={accountsOpen ? "page" : undefined}>
            <UsersRound size={17} /><span>账号管理</span>
            {accountsReadyCount > 0 && <small className="sidebar-agent-count" title={`共 ${accountsReadyCount} 个就绪账号`}>{accountsReadyCount}</small>}
          </button>
          {integrations.map(({ id, name, active: selected, running: on, setup, disabled, open }) => (
            <button key={id} className={"sidebar-link" + (selected ? " selected" : "")} aria-current={selected ? "page" : undefined}
              onClick={() => setup ? onSettings(id) : open()} disabled={!setup && (busy || disabled)}
              aria-label={(setup ? "配置 " : "打开 ") + name} title={(setup ? "配置 " : "打开 ") + name + (on ? "（运行中）" : "")}>
              <AgentIcon agentId={id} size={17} decorative />
              <span className="sidebar-integration-name">{name}</span>
              {on && <i className="sidebar-running-dot" aria-hidden="true" />}
            </button>
          ))}
        </div>
        <div className="sidebar-nav-group">
          <button className="sidebar-link sidebar-more" aria-expanded={more} onClick={toggleMore}><ChevronRight size={17} />更多</button>
          {tools.filter((tool) => more || tool.active).map(({ name, label, icon: Icon, active: selected, className = "", ...props }) => (
            <button key={name} className={"sidebar-link" + className + (selected ? " selected" : "")} aria-current={selected ? "page" : undefined} aria-label={label} {...props}>
              <Icon size={17} />{name}
            </button>
          ))}
        </div>
      </nav>
      <div className="sidebar-scroll">
        <div className="sidebar-section-heading">
          <span>项目</span>
          <span className="sidebar-section-actions">
            {onProjectRefresh && (
              <button
                className="icon-button"
                onClick={onProjectRefresh}
                aria-label="刷新项目文件"
                title="刷新项目文件：让环境立即看到在本机上所做的改动"
                disabled={busy || !running || projectRefreshing}
              >
                <RefreshCw size={14} className={projectRefreshing ? "spin" : undefined} />
              </button>
            )}
            <button
              className="icon-button"
              onClick={() => onOpenProject()}
              aria-label="添加项目"
              title={projectsAvailable ? "添加项目" : "当前环境尚未支持外部项目，文件保存在隔离工作目录中"}
              disabled={busy || !projectsAvailable}
            >
              <Plus size={15} />
            </button>
          </span>
        </div>
        {sessionError && (
          <div className="sidebar-session-error">
            <div role="alert">
              <div className="sidebar-session-error-heading">
                <CircleAlert size={16} aria-hidden="true" />
                <strong>会话列表暂未更新</strong>
              </div>
              <p>{sessionError}</p>
            </div>
            <button
              onClick={onSessionRefresh}
              disabled={sessionRefreshing || busy || !running}
              aria-busy={sessionRefreshing || undefined}
            >
              <RefreshCw size={14} aria-hidden="true" />
              {sessionRefreshing ? "正在读取…" : "重新读取会话"}
            </button>
          </div>
        )}
        {(() => {
          // Account-login terminals belong to no project; list them here so
          // they stay reachable while their authorization page is open.
          const rows = orphanLoginTerminals(tabs, projects, projectGroups);
          if (!rows.length) return null;
          const expanded = !collapsed[LOGIN_GROUP];
          return (
            <section className="sidebar-project sidebar-login-terminals" aria-label="账号登录终端">
              <div className={`project-heading ${rows.some((row) => row.id === active) ? "current-project" : ""}`}>
                <button
                  className="project-disclosure"
                  aria-expanded={expanded}
                  onClick={() => setCollapsed((previous) => ({ ...previous, [LOGIN_GROUP]: expanded }))}
                >
                  <KeyRound size={16} />
                  <span>账号登录</span>
                </button>
              </div>
              <div className={`project-children ${expanded ? "expanded" : ""}`} inert={!expanded}>
                <div>
                  <WorkspaceTabs
                    tabs={rows}
                    saved={saved}
                    agentsById={agentsById}
                    active={home || desktopOpen ? "" : active}
                    label="账号登录终端"
                    busy={busy}
                    ready={ready}
                    onSelect={onSelect}
                    onClose={onClose}
                    onRename={onRename}
                    onPin={onPin}
                    splitDrag={splitDrag}
                  />
                </div>
              </div>
            </section>
          );
        })()}
        {projects.map((path) => {
          const { project: group, folders, terminals, sessions: own } = byProject.get(path);
          const project = projectName(path, [group]);
          const rows = mixedSessionRows(terminals, own, saved, saved.sessionOrder?.[path], sessionBaseline.current);
          const expanded = !collapsed[path];
          const showAllSessions = Boolean(allSessionsShown[path]);
          const visibleRows = showAllSessions ? rows : rows.slice(0, SESSION_PREVIEW_LIMIT);
          const rowMetadata = {};
          for (const row of visibleRows) rowMetadata[row.id] = { ...saved[row.id], pinned: row.sessionPinned };
          return (
            <section
              className="sidebar-project"
              key={path}
              aria-label={`项目 ${project}`}
            >
              <div
                className={`project-heading ${folders.includes(workspace) ? "current-project" : ""}`}
              >
                <button
                  className="project-disclosure"
                  title={folders.join("\n")}
                  aria-expanded={expanded}
                  onClick={() => {
                    setCollapsed((previous) => ({
                      ...previous,
                      [path]: expanded,
                    }));
                    setAllSessionsShown((previous) => ({ ...previous, [path]: false }));
                    onProjectSelect(path);
                  }}
                >
                  {expanded ? <FolderOpen size={16} /> : <Folder size={16} />}
                  <span>{project}</span>
                </button>
                <button
                  className="icon-button"
                  aria-label={`打开 ${project} 的编辑器`}
                  title="在 code-server 中打开项目目录"
                  disabled={!ready || busy || !editorAvailable}
                  onClick={() => onEditor(path)}
                >
                  <ExternalLink size={15} />
                </button>
                <button
                  className="icon-button"
                  aria-label={`在 ${project} 新建终端`}
                  title="新建终端"
                  aria-haspopup="menu"
                  data-terminal-location={path}
                  disabled={!running || busy}
                  onClick={(event) => {
                    setCollapsed((previous) => ({
                      ...previous,
                      [path]: false,
                    }));
                    onNewTerminal(path, event.currentTarget);
                  }}
                >
                  <SquareTerminal size={15} />
                </button>
              </div>
              {terminalMenuAt(path)}
              {expanded && folders.length > 1 && <div className="sidebar-project-folders" aria-label={`${project} 的文件夹`}>
                {folders.map((folder, index) => <button key={folder} title={folder} disabled={!ready || busy || !editorAvailable} onClick={() => onEditor(folder)} aria-label={`打开文件夹 ${projectName(folder)} 的编辑器`}><Folder size={13} /><span>{projectName(folder)}</span>{index === 0 && <small>默认</small>}</button>)}
              </div>}
              <div
                className={`project-children ${expanded ? "expanded" : ""}`}
                inert={!expanded}
              >
                <div>
                  {!!rows.length && (
                    <WorkspaceTabs
                      tabs={visibleRows}
                      saved={rowMetadata}
                      agentsById={agentsById}
                      openingSession={openingSession}
                      sessionOpenError={sessionOpenError}
                      active={home || desktopOpen ? "" : active}
                      label={`${project} 的终端`}
                      busy={busy}
                      ready={ready}
                      onSelect={(id, ...args) => {
                        const row = rows.find(row => row.id === id);
                        if (row?.historySession) onSessionOpen(row.historySession);
                        else onSelect(id, ...args);
                      }}
                      onClose={(row, anchor) => row.historySession ? onSessionArchive(row.historySession, anchor) : onClose(row, anchor)}
                      onRename={row => row.historySession ? onSessionRename(row.historySession) : onRename(row)}
                      onPin={id => {
                        const row = rows.find(row => row.id === id);
                        if (row?.historySession) onSessionPin(row.historySession);
                        else onPin(id);
                      }}
                      onReorder={(from, to) => {
                        const order = rows.map(sessionKey);
                        const [moved] = order.splice(rows.findIndex(row => row.id === from), 1);
                        order.splice(rows.findIndex(row => row.id === to), 0, moved);
                        onSessionReorder(path, order);
                      }}
                      splitDrag={splitDrag}
                    />
                  )}
                  {rows.length > SESSION_PREVIEW_LIMIT && (
                    <button
                      className="project-session-toggle"
                      aria-expanded={showAllSessions}
                      onClick={() => setAllSessionsShown((previous) => ({
                        ...previous,
                        [path]: !showAllSessions,
                      }))}
                    >
                      {showAllSessions ? "收起显示" : "展开显示"}
                    </button>
                  )}
                  {!rows.length && !running && (
                    <p className="sidebar-empty">启动后可新建终端</p>
                  )}
                </div>
              </div>
            </section>
          );
        })}
        {!projects.length && (
          <p className="sidebar-empty">{projectsAvailable ? "打开本地文件夹开始工作" : "使用 PowerShell 管理隔离工作目录中的文件"}</p>
        )}
      </div>
      <div className="sidebar-bottom">
        <button className="sidebar-status" onClick={onSafety}>
          <i className={`status-dot ${network.mode}`} />
          <span>{healthy ? "环境运行正常" : runtimeLabel}</span>
          <GuestSystemIcon system={guestSystem} />
          <EnvironmentShield size={17} healthy={healthy} />
        </button>
        <div className="sidebar-footer-actions">
          <AccountMenu onSettings={onSettings} onConfirm={onAccountConfirm} onStatus={onAccountStatus} busy={busy} />
          <button className="icon-button" aria-label="设置" title={shortcut("设置 ⌘,")} onClick={() => onSettings("keyboard")}><Settings size={17} /></button>
          {updateAction}
        </div>
      </div>
      {showVirtualMachines && <Suspense fallback={null}><VirtualMachines onClose={() => setShowVirtualMachines(false)} /></Suspense>}
    </aside>
  );
}
