import React, { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { Folder, ListFilter, RefreshCw, Search, Trash2 } from "lucide-react";
import { api } from "./api";
import { InlineSelect } from "./inline-select";
import { ProviderMark } from "./provider-mark";
import { reuseItems } from "./poll-state.mjs";
import { createSessionList } from "./session-list.mjs";
import { isCodexSession, purgeCopy, selectionProvider, sessionListPath } from "./session-provider.mjs";
import { useWindowVisibility } from "./window-visibility";
import "./cli-sessions.css";

export const desktopSessionRequest = (path, options = {}) => api("/cli" + path, options.body, undefined, {}, { signal: options.signal });
export const sessionsChanged = () => window.dispatchEvent(new Event("cage-cli-sessions-changed"));
const archiveDate = new Intl.DateTimeFormat("zh-CN", {year:"numeric",month:"long",day:"numeric",hour:"2-digit",minute:"2-digit",hour12:false});
const projectLabel = path => path.replaceAll("\\", "/").split("/").filter(Boolean).at(-1) || path;
const archiveFilters = {all:"全部会话",pinned:"已置顶",deleting:"删除未完成"};

function ArchiveSelection({ items, selected, onToggle, disabled, label, children }) {
  const input = useRef(null);
  const count = items.filter(item => selected.has(item.id)).length;
  useEffect(() => { input.current.indeterminate = count > 0 && count < items.length; }, [count, items.length]);
  return <label className="archive-selection check-line">
    <input ref={input} type="checkbox" aria-label={label} checked={items.length > 0 && count === items.length}
      disabled={disabled} onChange={() => onToggle(items)} />
    {children && <span>{children}</span>}
  </label>;
}

// The window's session list (session-list.mjs): a stable store whose held
// request runs while the environment is ready and the window shows, and stops
// after the window has been hidden for a while. The hook does not subscribe:
// views that show the list use useSessionSnapshot or <SessionListView>, so a
// changed list re-renders only them (audit UI-4).
const HIDDEN_STOP_MS = 30000;
const listRequest = (path, { signal }) => api(path.replace(/^\/api/, ""), undefined, undefined, {}, { signal, empty: true });

// The providers the window's list asks for (codexSurfaces); the archive asks
// for the same set.
let windowProviders;

export function useCLISessions(enabled, visible, providers) {
  const [store] = useState(() => createSessionList({ request: listRequest, providers }));
  // Before the effect that starts the list, so it starts with these providers.
  useEffect(() => {
    windowProviders = providers;
    store.setProviders(providers);
  }, [store, providers]);
  useEffect(() => {
    const refresh = () => store.refresh();
    window.addEventListener("cage-cli-sessions-changed", refresh);
    return () => { window.removeEventListener("cage-cli-sessions-changed", refresh); store.stop(); };
  }, [store]);
  useEffect(() => {
    if (!enabled) { store.stop(); return; }
    if (visible) { store.start(); return; }
    const timer = setTimeout(() => store.stop(), HIDDEN_STOP_MS);
    return () => clearTimeout(timer);
  }, [store, enabled, visible]);
  return store;
}

// select must return a value held by the snapshot (not a new object).
export function useSessionSnapshot(store, select = (snapshot) => snapshot) {
  return useSyncExternalStore(store.subscribe, () => select(store.getSnapshot()));
}

export function SessionListView({ store, children }) {
  return children(useSessionSnapshot(store));
}

export function ArchivedSessions({ request = desktopSessionRequest, ready, onRestored, empty }) {
  const [sessions, setSessions] = useState(null);
  const [error, setError] = useState("");
  const [readError, setReadError] = useState("");
  const [busy, setBusy] = useState(false);
  const [confirming, setConfirming] = useState("");
  const [revision, setRevision] = useState(0);
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState("all");
  const [project, setProject] = useState("");
  const [selected, setSelected] = useState(new Set());
  const [resultMessage, setResultMessage] = useState("");
  const windowVisible = useWindowVisibility();
  const [progress, setProgress] = useState(null);
  useEffect(() => {
    if (busy || !windowVisible) return;
    const controller = new AbortController();
    let timer;
    const load = async () => {
      try {
        // The desktop asks for Codex rows; the phone lists both already, and an
        // older phone link may refuse parameters it does not know.
        const result = await request(request === desktopSessionRequest
          ? sessionListPath({ archived: true, providers: windowProviders }).replace(/^\/api\/cli/, "") : "/sessions?archived=true", { signal: controller.signal });
        if (!controller.signal.aborted) {
          const list = result.sessions || [];
          setSessions(previous => previous ? reuseItems(previous, list) : list); setReadError(result.notice || "");
          setSelected(previous => previous.size ? new Set(list.filter(item => previous.has(item.id)).map(item => item.id)) : previous);
        }
      } catch (error) { if (!controller.signal.aborted) setReadError(error.message); }
      if (!controller.signal.aborted) timer = setTimeout(load, 5000);
    };
    void load();
    return () => { controller.abort(); clearTimeout(timer); };
  }, [request, revision, busy, windowVisible]);
  const change = async (items, operation) => {
    if (busy) return;
    setBusy(true); setError(""); setResultMessage("");
    setProgress({done:0, total:items.length});
    const completed = new Set(), failures = [];
    try {
      for (const session of items) {
        try {
          await request("/sessions/" + session.id + "/" + operation, {body:operation === "purge" ? {confirm:true} : {}});
          completed.add(session.id);
        } catch (error) { failures.push({session, message:error.message}); }
        setProgress({done:completed.size + failures.length, total:items.length});
      }
      setSessions(list => list.filter(item => !completed.has(item.id)));
      setSelected(previous => new Set([...previous].filter(id => !completed.has(id))));
      if (completed.size || confirming === "bulk") setConfirming("");
      if (completed.size) {
        setResultMessage(`已${operation === "restore" ? "取消归档" : "永久删除"} ${completed.size} 个会话。`);
        sessionsChanged();
      }
      if (failures.length) setError(`${failures.length} 个会话处理失败：${failures.map(({session,message}) => `“${session.title || "新会话"}”：${message}`).join("；")}`);
      if (operation === "restore") for (const id of completed) onRestored?.(id);
    } finally { setBusy(false); setProgress(null); }
  };
  const resetSelection = (setter, value) => {
    setter(value); setSelected(new Set()); setConfirming(""); setResultMessage("");
  };
  const toggleSelection = items => {
    const all = items.every(item => selected.has(item.id));
    setSelected(previous => {
      const next = new Set(previous);
      for (const item of items) { if (all) next.delete(item.id); else next.add(item.id); }
      return next;
    });
    setConfirming(""); setResultMessage("");
  };
  const projects = [...new Set(sessions?.map(session => session.workspace) || [])];
  const names = projects.map(projectLabel), unique = new Map();
  for (const name of names) unique.set(name, !unique.has(name));
  const selectedProject = projects.includes(project) ? project : "";
  const search = query.trim().toLocaleLowerCase();
  const groups = new Map();
  for (const session of sessions || []) {
    if (selectedProject && session.workspace !== selectedProject) continue;
    if (filter === "pinned" && !session.pinned || filter === "deleting" && !session.deleting) continue;
    if (search && !(session.title + " " + session.workspace).toLocaleLowerCase().includes(search)) continue;
    if (!groups.has(session.workspace)) groups.set(session.workspace, []);
    groups.get(session.workspace).push(session);
  }
  const visible = [...groups.values()].flat();
  const selectedItems = visible.filter(session => selected.has(session.id));
  const hasDeleting = selectedItems.some(session => session.deleting);
  const confirmBulk = () => {
    // Polling may hide rows without changing the filter. Only the rows
    // visible at this click can remain selected through confirmation.
    setSelected(new Set(selectedItems.map(item => item.id)));
    setConfirming("bulk");
  };
  return <section className="archived-sessions" aria-label="已归档会话">
    <h2 className="archive-page-title">已归档会话</h2>
    <div className="archive-toolbar">
      <div className="archive-search"><Search size={18} aria-hidden="true" />
        <input type="search" aria-label="搜索已归档的会话" placeholder="搜索已归档的会话" value={query} disabled={busy} onChange={event => resetSelection(setQuery, event.target.value)} />
      </div>
      <InlineSelect aria-label="会话筛选" value={filter} disabled={busy} onValueChange={value => resetSelection(setFilter, value)}
        displayLabel={<span className="archive-filter-label"><ListFilter size={17}/><span>{archiveFilters[filter]}</span></span>}>
        {Object.entries(archiveFilters).map(([value,label]) => <option key={value} value={value}>{label}</option>)}
      </InlineSelect>
      <InlineSelect aria-label="项目筛选" value={selectedProject} disabled={busy} onValueChange={value => resetSelection(setProject, value)}
        displayLabel={<span className="archive-filter-label"><Folder size={17}/><span>{selectedProject ? projectLabel(selectedProject) : "所有项目"}</span></span>}>
        <option value="">所有项目</option>
        {projects.map((path, i) => <option key={path} value={path}>{unique.get(names[i]) ? names[i] : path}</option>)}
      </InlineSelect>
    </div>
    {visible.length > 0 && <div className="archive-bulk-toolbar" role="group" aria-label="批量处理会话">
      <ArchiveSelection items={visible} selected={selected} onToggle={toggleSelection} disabled={busy} label="全选当前筛选结果">全选</ArchiveSelection>
      <span className="archive-note">已选择 {selectedItems.length} 个会话</span>
      <div className="archived-session-actions">
        <button className="archive-button" disabled={busy || !selectedItems.length} onClick={() => resetSelection(setSelected, new Set())}>清空选择</button>
        <button className="archive-restore" disabled={busy || !selectedItems.length || hasDeleting} onClick={() => change(selectedItems, "restore")}>批量取消归档</button>
        <button className="archive-button archive-delete" disabled={busy || !ready || !selectedItems.length} onClick={confirmBulk}>批量删除</button>
      </div>
      {hasDeleting && <p className="archive-note archive-bulk-note">所选会话包含删除未完成项，请取消选择这些会话后再取消归档。</p>}
    </div>}
    {progress && <p role="status" className="archive-note">正在处理 {progress.done} / {progress.total} 个会话…</p>}
    {resultMessage && <p role="status" className="archive-note">{resultMessage}</p>}
    {confirming === "bulk" && selectedItems.length > 0 && <div className="archive-confirm" role="group" aria-label="确认批量永久删除会话">
      <p>{purgeCopy(selectionProvider(selectedItems), "", selectedItems.length, true)}</p>
      <div className="archived-session-actions"><button className="archive-button" disabled={busy} onClick={() => setConfirming("")}>取消</button>
        <button className="archive-button archive-delete" disabled={busy || !ready} onClick={() => change(selectedItems, "purge")}>永久删除所选会话</button></div>
    </div>}
    {(error || readError) && <div role="alert" className="archive-error">{error || readError}
      {readError && <button className="archive-button" onClick={() => setRevision(value => value + 1)} disabled={busy}>重新读取</button>}
    </div>}
    {!sessions && !readError && <p role="status">正在读取…</p>}
    {sessions?.length === 0 && (empty || <p className="archive-note">暂无已归档会话。</p>)}
    {Boolean(sessions?.length) && !groups.size && <p className="archive-note">没有符合筛选条件的已归档会话。</p>}
    {[...groups].map(([path,items]) => <section className="archive-project" key={path} aria-label={projectLabel(path) + "的已归档会话"}>
      <header className="archive-project-heading">
        <ArchiveSelection items={items} selected={selected} onToggle={toggleSelection} disabled={busy} label={`全选项目 ${path} 的当前筛选结果`} />
        <Folder size={18}/><h3 title={path}>{projectLabel(path)}</h3><span>{items.length} 个会话</span></header>
      <div className="archive-project-list">{items.map(session => {
        const date = new Date(session.updated_at);
        return <article className="archived-session" key={session.id}>
          <div className="archived-session-row">
            <ArchiveSelection items={[session]} selected={selected} onToggle={toggleSelection} disabled={busy} label={`选择会话 ${session.title || "新会话"}`} />
            <div className="archived-session-title"><h4>{isCodexSession(session) && <ProviderMark provider="codex" size={14} className="archived-provider" />}{session.title || "新会话"}</h4>
              {!Number.isNaN(date.valueOf()) && <time dateTime={session.updated_at}>{archiveDate.format(date)}</time>}
            </div>
            <div className="archived-session-actions">
              <button className="archive-icon-button" aria-label={session.deleting ? "重试删除" : "删除会话"} title={session.deleting ? "重试删除" : "删除会话"}
                disabled={busy || !ready} onClick={() => session.deleting ? change([session], "purge") : setConfirming(session.id)}>
                {session.deleting ? <RefreshCw size={16}/> : <Trash2 size={16}/>}</button>
              <button className="archive-restore" disabled={busy || session.deleting} onClick={() => change([session], "restore")}>取消归档</button>
            </div>
          </div>
          {session.deleting && <p className="archive-note">永久删除尚未完成，连接恢复后可重试。</p>}
          {confirming === session.id && <div className="archive-confirm" role="group" aria-label="确认永久删除会话">
            <p>{purgeCopy(isCodexSession(session) ? "codex" : "", session.title)}</p>
            <div className="archived-session-actions"><button className="archive-button" disabled={busy} onClick={() => setConfirming("")}>取消</button>
              <button className="archive-button archive-delete" disabled={busy || !ready} onClick={() => change([session], "purge")}>永久删除</button></div>
          </div>}
        </article>;
      })}</div>
    </section>)}
    {!ready && <p className="archive-note">启动主机环境后可以永久删除会话的原始记录。</p>}
  </section>;
}
