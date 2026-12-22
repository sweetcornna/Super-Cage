import React, { useState } from "react";
import { PanelTop, RefreshCw, ServerCog, Settings, SlidersHorizontal, TerminalSquare, X, Zap } from "lucide-react";
import { AgentIcon } from "./agent-icon";
import { directAvailable, managedSupported, versionLabel } from "./integration-state.mjs";
import "./integration-header.css";

const names = { t3code: "T3 Code", magpie: "Magpie" };

function HeaderButton({ label, title = label, icon: Icon, spin, ...props }) {
  return <button type="button" className="icon-button" aria-label={label} title={title} {...props}>
    <Icon size={14} aria-hidden="true" className={spin ? "spin" : undefined} />
  </button>;
}

// The slim header over a T3 Code or Magpie page: it replaces the tab strip and
// address bar, which the 显示完整浏览器栏 button brings back.
export function IntegrationHeader({
  id, tab, store, ready, busy, compact = false, sidebarButton, exitButton, menu,
  onReload, onOpenDirect, onOpenTUI, onRestart, onToggleBrowserBar, onOfficialSettings, onSettings, onClose,
}) {
  const [restarting, setRestarting] = useState(false);
  const name = names[id];
  const external = store.mode === "external";
  const managed = !external && managedSupported(store);
  const restart = async () => {
    setRestarting(true);
    try { await onRestart(); } finally { setRestarting(false); }
  };
  return (
    <header className={"chrome integration-chrome" + (compact ? " split-chrome" : "")} data-browser-tab={tab.id}>
      <div className="integration-header-row">
        {sidebarButton}
        <div className="integration-header-identity">
          <AgentIcon agentId={id} size={18} />
          <strong>{name}</strong>
          <span className={"integration-state" + (store.running || external ? " on" : "")} title={store.url || name}>
            {external ? "外部实例" : store.running ? (store.version ? versionLabel(store.version) : "运行中") : "待启动"}
          </span>
        </div>
        <div className="integration-header-actions">
          <HeaderButton label={"重新加载 " + name} title="重新加载页面" icon={RefreshCw} disabled={!ready || busy} onClick={onReload} />
          {directAvailable(store) && <HeaderButton label="原生极速窗口" title="在新窗口中直接打开" icon={Zap} disabled={busy} onClick={onOpenDirect} />}
          {managed && onOpenTUI && <HeaderButton label={"打开 " + name + " TUI"} icon={TerminalSquare} disabled={!ready || busy} onClick={onOpenTUI} />}
          {managed && <HeaderButton label={"重启 " + name} title={"重启 " + name + " 服务"} icon={ServerCog} spin={restarting}
            disabled={!ready || busy || restarting} onClick={restart} />}
          <HeaderButton label="显示完整浏览器栏" title="显示标签栏与地址栏" icon={PanelTop}
            {...{ ["data-" + id + "-chrome-toggle"]: "true" }} onClick={onToggleBrowserBar} />
          <HeaderButton label={name + " 官方设置"} title={"打开 " + name + " 自己的设置页"} icon={SlidersHorizontal} disabled={!ready || busy} onClick={onOfficialSettings} />
          <HeaderButton label={name + " 接入设置"} title={"在 Super Cage 中设置 " + name} icon={Settings} onClick={onSettings} />
          {exitButton}
          <HeaderButton label={"关闭 " + name + " 标签"} title="关闭标签" icon={X} disabled={busy} onClick={onClose} />
        </div>
      </div>
      {menu}
      {busy && <div className="progress-line" />}
    </header>
  );
}
