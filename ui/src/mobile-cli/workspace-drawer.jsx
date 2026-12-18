import React, { useEffect, useMemo, useRef } from "react";
import { Folder, FolderOpen, Globe2, LayoutGrid, LoaderCircle, LogOut, Monitor, Plus, Power, Settings, Sparkles, SquarePen, SquareTerminal } from "lucide-react";
import { backToPortal, chooseDesktop, deviceMode, portalFrame, useBackDismiss, webPhone } from "./web-shell.mjs";

const modal = (dialog) => { try { return dialog.matches(":modal"); } catch { return false; } };
import { projectRows } from "../session-order.mjs";
import { shortDateTime } from "../local-time.mjs";
import { Logo } from "./doodles";
import { InlineSelect } from "./inline-select";
import { SessionRow, sortSessions } from "./session-row";

export const workspaceCoreTools = [
  {id:"terminal", name:"终端", icon:SquareTerminal},
  {id:"files", name:"文件", icon:Folder},
  {id:"environment", name:"环境", icon:Power},
];

export const workspaceTools = [
  {id:"browser", name:"浏览器", icon:Globe2},
  {id:"claude", name:"Claude.ai", icon:Sparkles},
  {id:"desktop", name:"Claude Desktop", icon:Monitor},
];

function projectSessions(catalog, project) {
  const folders = new Set(project.folders?.length ? project.folders : [project.path]);
  return catalog.sessions.filter(s => folders.has(s.workspace)).sort(sortSessions);
}

export function CodeNavigation({catalog, project, current, creating, onProject, onSession, onNew, onAction}) {
  if (!catalog) return <p className="nav-note" role="status">正在读取项目…</p>;
  if (!project) return <p className="nav-note">请先在电脑 Super Cage 打开项目。</p>;
  const sessions = projectSessions(catalog, project);
  return <section className="code-navigation" aria-label="Claude Code 项目和会话">
    <div className="project-field">
      <InlineSelect label="选择项目" icon={<FolderOpen size={16} />} value={project.path}
        disabled={creating} onChange={onProject} options={catalog.projects.map(p => ({
          value:p.path, label:p.name, optionLabel:p.name + " · " + p.path,
        }))} />
    </div>
    <div className="row-heading"><h2>会话</h2><button type="button" className="nav-new" onClick={onNew} disabled={creating || !catalog.ready}>
      {creating ? <LoaderCircle size={15} className="spin" /> : <Plus size={15} />}新建会话</button></div>
    {sessions.length ? <ul className="session-list">{sessions.map(s => <SessionRow key={s.id} session={s} current={current === s.id}
      disabled={creating} onSelect={() => onSession(s.workspace || project.path, s.id)} onAction={onAction} detail={shortDateTime(s.updated_at)}/>)}</ul>
      : <p className="nav-note">{catalog.ready ? "这个项目还没有会话。" : "请先启动环境。"}</p>}
  </section>;
}

export function ProjectTree({catalog, projectPath, sessionID, expanded, toggle, creating, onNew, onSession, onAction, emptyHint = "请在电脑 Super Cage 打开项目。"}) {
  const projects = catalog?.projects || [];
  const rows = useMemo(() => {
    const grouped = projectRows(projects, catalog?.sessions || []);
    for (const row of grouped.values()) row.sessions.sort(sortSessions);
    return grouped;
  }, [projects, catalog?.sessions]);
  const repeated = useMemo(() => {
    const seen = new Set(), duplicates = new Set();
    for (const { name } of projects) {
      if (seen.has(name)) duplicates.add(name);
      seen.add(name);
    }
    return duplicates;
  }, [projects]);
  return <section className="project-tree" aria-label="项目和会话">
    <h2>对话</h2>
    {catalog?.shared_sessions === false && <p className="nav-note">当前启动配置使用独立移动会话。共享电脑终端需要使用 claude 启动命令。</p>}
    {!catalog ? <p className="nav-note" role="status">正在读取项目…</p> :
      !projects.length ? <p className="nav-note">{emptyHint}</p> : projects.map((project, index) => {
        const path = project.path;
        const open = expanded.get(path) ?? (path === projectPath || index === 0);
        const name = repeated.has(project.name) ? path : project.name;
        const sessions = open && rows.get(path).sessions;
        return <div className="tree-project" key={path}>
          <div className="tree-row">
            <button type="button" className="tree-folder" title={path} aria-label={"项目 " + name}
              aria-expanded={open} onClick={() => toggle(path, !open)}>
              {open ? <FolderOpen size={17} /> : <Folder size={17} />}
              <span>{name}</span>
            </button>
            <button type="button" className="icon-button tree-new" aria-label={"在 " + name + " 新建会话"}
              title={"在 " + name + " 新建会话"} disabled={creating || !catalog.ready} onClick={() => onNew(project)}>
              <Plus size={16} />
            </button>
          </div>
          {open && <ul className="tree-sessions" aria-label={name + "的会话"}>
            {sessions.length ? sessions.map(s => <SessionRow key={s.id} session={s} current={s.id === sessionID} disabled={creating}
              onSelect={() => onSession(s.workspace, s.id)} onAction={onAction}/>) : <li className="tree-empty">暂无会话</li>}
          </ul>}
        </div>;
      })}
  </section>;
}

export function WorkspaceDrawer({open, docked = false, active, name, tools = workspaceTools, coreTools = workspaceCoreTools, envTone, onHome, onClose, onTool, onExit, onSettings, nativePhone, children}) {
  const panel = useRef(null);
  useBackDismiss(open && !docked, onClose);
  useEffect(() => {
    const dialog = panel.current;
    let frame;
    let timer;
    if (docked) {
      // Two panes: the panel stays beside the page, not over it.
      if (dialog.open && modal(dialog)) dialog.close();
      if (!dialog.open) {
        // show() moves focus into the panel; beside the page, focus stays where it was.
        const previous = document.activeElement;
        dialog.show();
        if (previous && previous !== document.body && previous.isConnected) previous.focus({ preventScroll: true });
        else if (dialog.contains(document.activeElement)) document.activeElement.blur();
      }
      dialog.dataset.visible = "true";
    } else if (open) {
      if (dialog.open && !modal(dialog)) dialog.close();
      if (!dialog.open) dialog.showModal();
      frame = requestAnimationFrame(() => { frame = requestAnimationFrame(() => { dialog.dataset.visible = "true"; }); });
    } else if (dialog.open) {
      delete dialog.dataset.visible;
      if (matchMedia("(prefers-reduced-motion: reduce)").matches) dialog.close();
      else timer = setTimeout(() => dialog.close(), 240);
    }
    return () => { cancelAnimationFrame(frame); clearTimeout(timer); };
  }, [open, docked]);
  return <dialog className={"workspace-drawer" + (docked ? " docked" : "")} ref={panel} aria-label="工作区侧栏"
    onCancel={event => {event.preventDefault(); if (!docked) onClose();}}
    onClick={event => {
      if (docked || event.target !== panel.current) return;
      const rect = panel.current.getBoundingClientRect();
      if (event.clientX < rect.left || event.clientX >= rect.right || event.clientY < rect.top || event.clientY >= rect.bottom) onClose();
    }}>
    <header className="drawer-heading"><Logo className="drawer-logo" /><div className="drawer-brand"><h2>Super Cage</h2><small>{name || "远程工作台"}</small></div></header>
    <div className="drawer-content">
      <button type="button" className="drawer-new" onClick={onHome}><SquarePen size={18} />新对话</button>
      <nav className="workspace-tools" aria-label="工具">{[...coreTools, ...tools].map(({id, name:toolName, icon:Icon}) =>
        <button key={id} type="button" className="tool-link" aria-current={id === active ? "page" : undefined} onClick={() => onTool(id)}>
          <Icon size={19} /><span>{toolName}</span>{id === "environment" && envTone && <i className={"env-dot " + envTone} />}
        </button>)}</nav>
      {children}
    </div>
    <footer className="drawer-footer"><button className="drawer-exit" type="button" onClick={onSettings}><Settings size={18}/>设置</button>
      {deviceMode ? <button className="drawer-exit" type="button" onClick={() => import("./device-bar.mjs").then(bar => bar.leaveDevice())}><LogOut size={18}/>返回本机</button> : webPhone ? <>
        {portalFrame && <button className="drawer-exit" type="button" onClick={backToPortal}><LayoutGrid size={18}/>返回门户</button>}
        <button className="drawer-exit" type="button" onClick={chooseDesktop}><Monitor size={18}/>电脑版</button>
      </> : <a className="drawer-exit" href={nativePhone ? "cage://home" : "/"}
      onClick={event => {if (onExit()) event.preventDefault();}}><LogOut size={18}/>退出</a>}</footer>
  </dialog>;
}
