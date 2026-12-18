import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { createRoot } from "react-dom/client";
import { Archive, ArrowDown, ArrowLeft, Check, Copy, History, LoaderCircle, Menu, Monitor, RefreshCw, SquarePen } from "lucide-react";
import { RemoteDisplay } from "./remote-browser";
import { CodeNavigation, ProjectTree, WorkspaceDrawer, workspaceCoreTools, workspaceTools } from "./workspace-drawer";
import { Home } from "./home";
import { Composer, useAttachments } from "./composer";
import { EnvironmentView, useEnvironment } from "./environment";
import { environmentSummary } from "./environment-state.mjs";
import { TerminalsView } from "./terminals";
import { FilesView } from "./files";
import { Doodle, Logo } from "./doodles";
import { ProviderBadge, SessionActionDialog } from "./session-row";
import { deviceCommand, haptic } from "./device-navigation.mjs";
import { accessDenied, request, sessionPath } from "./transport.mjs";
import { recoverPendingMessage, retryableSessionError, sessionFailureMessage, sessionRetryDelay, sessionRetryLimit } from "./session-recovery.mjs";
import { ArchivedSessions } from "../cli-sessions";
import { SessionAccount } from "../session-account";
import "./mobile.css";
import "./super.css";
import { IconHints } from "../icon-hints.jsx";
import { deviceMode, edgeSwipe, openExternal, overlayPop, useDocked, useWebTenant, webPhone, writeRoute } from "./web-shell.mjs";
import { afterOutcome, HOLD_SECONDS, initialPoll, MIN_SPACING_MS, pollQuery, requestDeadline, requestDeadlineMs } from "../session-poll.mjs";
import { copyReply } from "./copy.mjs";
import { mergeCatalog } from "./catalog.mjs";
import { keepSame } from "../poll-state.mjs";
import { MessageBody, ToolActivity, TranscriptContext } from "./transcript";
import { TaskCount, TaskSheet, TaskStrip } from "./task-views";
import { EarlierSheet } from "./earlier";
import { earlierCount } from "../earlier-parts.mjs";

// Whether the server holds session reads (its list answers carry
// "revision"); a transcript read sends wait only then.
const sessionHold = { supported: false };

const labels = {
	queued: "消息已送达",
  running: "正在运行", stopping: "正在停止", completed: "已完成",
  failed: "运行失败", stopped: "已停止", interrupted: "运行中断",
};
const active = (status) => status === "running" || status === "stopping" || status === "queued";
const nativePhone = navigator.userAgent.includes("CageMobile/1");
const phoneWorkspace = nativePhone || location.pathname === "/" || deviceMode;
function route() {
  const value = history.state?.cageCLI || (new URLSearchParams(location.search).get("page") === "archived" ? {tool:"archived"} : null);
  const id = value?.displayID || value?.browser;
  const displayID = typeof id === "string" && /^[a-f0-9-]{36}$/.test(id) ? id : "";
  const tool = ["settings", "archived", "terminal", "files", "environment"].includes(value?.tool) ? value.tool : displayID && ["browser", "claude", "desktop"].includes(value.tool) ? value.tool : displayID ? "browser" : "code";
  const terminal = typeof value?.terminal === "string" && /^[0-9a-f]{16}$/.test(value.terminal) ? value.terminal : "";
  return {tool, displayID, project: typeof value?.project === "string" ? value.project : "", session: typeof value?.session === "string" ? value.session : "",
    terminal, folder: value?.folder, path: typeof value?.path === "string" ? value.path : ""};
}

function Status({ value, awaitingApproval, children }) {
  const tone = active(value) ? "live" : value === "failed" || value === "interrupted" ? "bad" : "";
  return <span className={"status-label " + tone} role="status"><i className="status-dot" />{awaitingApproval ? "等待审批" : labels[value] || "就绪"}{children}</span>;
}
function Notice({ children, onRetry, label = "重新读取" }) {
  return <div className="notice" role="alert">{children}
    {onRetry && <button type="button" className="action secondary" onClick={onRetry}><RefreshCw size={15} />{label}</button>}
  </div>;
}
function Empty({ icon: Icon, title, children }) {
  return <div className="center-message"><Icon size={25} strokeWidth={1.6} /><strong>{title}</strong>{children && <p className="note">{children}</p>}</div>;
}

function App() {
  const [current, setCurrent] = useState(route);
  const [addressSlot, setAddressSlot] = useState(null);
  const [drawer, setDrawer] = useState(false);
  const [titleSlot, setTitleSlot] = useState(null);
  const [provider, setProvider] = useState(() => localStorage.getItem("super-cage-provider") === "codex" ? "codex" : "claude");
  useEffect(() => { localStorage.setItem("super-cage-provider", provider); }, [provider]);
  const drafts = useRef(new Map());
  const [expanded, setExpanded] = useState(() => new Map());
  const [catalog, setCatalog] = useState(null);
  const [error, setError] = useState("");
  const [gate, setGate] = useState("");
  const [refresh, setRefresh] = useState(0);
  const [visible, setVisible] = useState(!document.hidden);
  const [startError, setStartError] = useState("");
  const [creating, setCreating] = useState(false);
  const [sessionAction, setSessionAction] = useState(null);
  const [earlierSession, setEarlierSession] = useState(null);
  const [actionBusy, setActionBusy] = useState(false);
  const [sessionActionError, setSessionActionError] = useState("");
  const mutationBusy = useRef(false);
  const catalogGeneration = useRef(0);
  const archivedSessions = useRef(new Set());
  const [devices, setDevices] = useState(() => window.__cageDevices || { current: "", devices: [] });
  const createRequest = useRef(null);
  const openBrowserRequest = useRef(null);
  const browserControls = useRef(null);
  const createBusy = useRef(false);
  const pageGeneration = useRef(0);
  const accessGeneration = useRef(0);
  const refreshAll = useCallback(() => setRefresh((n) => n + 1), []);
  useEffect(() => {
    const update = event => setDevices(event.detail);
    window.addEventListener("cage-devices", update);
    // Native bridges may become available after the document starts loading.
    if (window.__cageDevices) setDevices(window.__cageDevices);
    return () => window.removeEventListener("cage-devices", update);
  }, []);
  // A virtual machine on a Super Cage server keeps its portal name. Its remote browser
  // and Claude Desktop need a paired computer, so links open on the phone.
  const device = devices.devices.find(d => d.id === devices.current);
  const webTenant = useWebTenant();
  const docked = useDocked();
  const serverVM = device?.kind === "tenant" || webTenant;
  useEffect(() => {
    if (catalog?.host && devices.current && !serverVM) deviceCommand("name", { id: devices.current, name: catalog.host });
  }, [catalog?.host, devices.current, serverVM]);
  const openWeb = useCallback((url, tool) => {
    if (serverVM) { if (!deviceCommand("open-url", { url })) openExternal(url); }
    else tool(url);
  }, [serverVM]);
  const restricted = useCallback((error) => {
    pageGeneration.current++;
    accessGeneration.current++;
    drafts.current.clear();
    setSessionAction(null);
    if (route().displayID) {
      const next = {...route(), tool: "code", displayID: ""};
      writeRoute(next, false);
      setCurrent(next);
    }
    setGate(error.message); setStartError(""); setCatalog(null); setError("");
  }, []);
  useEffect(() => {
    const goBack = () => { if (overlayPop()) return; openBrowserRequest.current = null; pageGeneration.current++; setCurrent(route()); setDrawer(false); setError(""); };
    const visibility = () => setVisible(!document.hidden);
    const viewport = window.visualViewport;
    const resize = () => {
      if (viewport?.scale === 1) document.documentElement.style.setProperty("--mobile-height", viewport.height + "px");
    };
    resize();
    window.addEventListener("popstate", goBack);
    window.addEventListener("online", refreshAll);
    document.addEventListener("visibilitychange", visibility);
    viewport?.addEventListener("resize", resize);
    return () => {
      window.removeEventListener("popstate", goBack);
      window.removeEventListener("online", refreshAll);
      document.removeEventListener("visibilitychange", visibility);
      viewport?.removeEventListener("resize", resize);
    };
  }, [refreshAll]);
  useEffect(() => {
    if (!visible) return;
    const controller = new AbortController();
    const expectedAccess = accessGeneration.current;
    let timer;
    // The session list is held by the server while it is unchanged
    // (after=<revision>&wait=25, ../session-poll.mjs); an older server, or a
    // link that refuses the held form, keeps the 5 s polling.
    let poll = initialPoll();
    // The projects keep their 5 s cadence: a held list can answer every
    // second during a turn, or not for 25 s.
    let projects = null, projectsAt = 0;
    const load = async () => {
      const expectedCatalog = catalogGeneration.current;
      // A failed list read marks rows inactive. Fetch their actual state on recovery.
      const { after, wait } = pollQuery(poll.failures ? initialPoll() : poll);
      const started = Date.now();
      // A list that never answers is dropped and asked again (with backoff).
      const deadline = requestDeadline(controller.signal, requestDeadlineMs(wait));
      const timed = { signal: deadline.signal };
      let outcome;
      try {
        const fresh = !projects || started - projectsAt >= 5000;
        const [info, list] = await Promise.all([fresh ? request("/projects", timed) : projects,
          request("/sessions" + (after ? "?after=" + encodeURIComponent(after) + (wait ? "&wait=" + wait : "") : ""), timed)]);
        if (controller.signal.aborted || expectedAccess !== accessGeneration.current || expectedCatalog !== catalogGeneration.current) return;
        if (fresh) { projects = info; projectsAt = started; }
        if (list) {
          for (const session of list.sessions || []) archivedSessions.current.delete(session.id);
          sessionHold.supported = Boolean(list.revision);
          setCatalog(previous => mergeCatalog(previous, info, list)); setGate(""); setError(list.notice || "");
          outcome = { status: 200, revision: list.revision };
        } else {
          // Unchanged: keep the rows; the projects may still have moved.
          setCatalog(previous => previous ? keepSame(previous, { ...info, sessions: previous.sessions }) : previous); setGate("");
          outcome = { status: 204 };
        }
      } catch (error) {
        if (controller.signal.aborted || expectedAccess !== accessGeneration.current || expectedCatalog !== catalogGeneration.current) return;
        if (accessDenied(error)) { restricted(error); return; }
        if (wait && (error.status === 400 || error.status === 404)) {
          sessionHold.supported = false;
          outcome = { status: error.status };
        } else {
          setError(deadline.expired() ? "会话列表暂时没有回应，正在重试" : error.message);
          setCatalog(previous => previous && ({...previous, sessions:previous.sessions.map(session => ({...session, active:false}))}));
          outcome = { error: true };
        }
      } finally {
        deadline.done();
      }
      const step = afterOutcome(poll, outcome, { started, ended: Date.now(), wait, interval: 5000 });
      poll = step.poll;
      if (!controller.signal.aborted && (drawer || docked || current.tool !== "code" || !current.session)) timer = setTimeout(load, step.delay);
    };
    void load();
    return () => { clearTimeout(timer); controller.abort(); };
  }, [refresh, visible, restricted, current.session, current.tool, drawer, docked]);
  const envActive = drawer || current.tool === "environment" || (current.tool === "code" && !current.session);
  const env = useEnvironment({ active: phoneWorkspace && envActive && !gate, visible, onDenied: restricted });
  const envTone = env.status ? environmentSummary(env.status).tone : "";
  const navigate = (next, push) => {
    pageGeneration.current++;
    setStartError("");
    writeRoute(next, push);
    setCurrent(next);
  };
  const open = (project, session = "", push = false) => {
    navigate({tool: "code", displayID: "", project, session}, push);
    setError("");
  };
  const updateSession = useCallback((snapshot) => {
    setCatalog((old) => {
      if (!old) return old;
      const { id, workspace, title, revision, updated_at, generation, pinned, custom_title, metadata_set, active, provider, running_tasks, earlier_parts } = snapshot;
      if (archivedSessions.current.has(id)) return old;
      const previous = old.sessions.find((s) => s.id === id);
      if (previous && previous.generation === generation && previous.revision >= revision) return old;
      return { ...old, sessions: [{ id, workspace, title, revision, updated_at, generation, pinned, custom_title, metadata_set, active, ...(provider ? {provider} : {}), ...(running_tasks ? {running_tasks} : {}), ...(earlier_parts ? {earlier_parts} : {}) }, ...old.sessions.filter((s) => s.id !== id)] };
    });
  }, []);
  const projects = catalog?.projects || [];
  const project = projects.find((p) => p.path === current.project || p.folders?.includes(current.project)) || projects[0];
  const missingSession = useCallback(() => {
    const selected = route();
    drafts.current.delete(selected.session);
    const next = {...selected, session:""};
    writeRoute(next, false); setCurrent(next); setDrawer(phoneWorkspace); refreshAll();
  }, [refreshAll]);
  const mutateSession = async (kind, target, body) => {
    if (mutationBusy.current) return;
    mutationBusy.current = true; setActionBusy(true); setSessionActionError("");
    catalogGeneration.current++;
    try {
      const result = await request(sessionPath(target.id) + (kind === "archive" ? "/archive" : "/metadata"), {body});
      if (kind === "archive") {
        archivedSessions.current.add(target.id);
        drafts.current.delete(target.id);
        setCatalog(old => old && ({...old, sessions:old.sessions.filter(s => s.id !== target.id)}));
        if (route().session === target.id) missingSession();
      } else updateSession(result);
      setSessionAction(null);
    } catch (error) {
      if (accessDenied(error)) restricted(error);
      else if (kind === "pin") setError(error.message);
      else setSessionActionError(error.message);
    } finally {
      catalogGeneration.current++;
      mutationBusy.current = false; setActionBusy(false); refreshAll();
    }
  };
  const chooseSessionAction = (kind, target) => {
    if (mutationBusy.current) return;
    if (kind === "pin") void mutateSession(kind, target, {pinned:!target.pinned});
    else if (kind === "earlier") setEarlierSession(target);
    else { setSessionActionError(""); setSessionAction({kind, session:target}); }
  };
  const start = async (target, first) => {
    if (!target || createBusy.current || !catalog.ready) return;
    createBusy.current = true; setCreating(true); setError(""); setStartError("");
    const generation = pageGeneration.current;
    try {
      const kind = first?.provider === "codex" ? "codex" : "claude";
      if (createRequest.current?.workspace !== target.path || (createRequest.current.provider || "claude") !== kind) createRequest.current = {
        id: crypto.randomUUID(), workspace: target.path, ...(catalog.shared_sessions && kind === "claude" ? {shared:true} : {}),
        ...(kind === "codex" ? {provider:"codex"} : {}),
      };
      const session = await request("/sessions", { body: createRequest.current });
      createRequest.current = null;
      if (generation !== pageGeneration.current) return;
      updateSession(session);
      if (first?.text) drafts.current.set(session.id, {text:first.text, auto:true});
      setExpanded(previous => new Map(previous).set(target.path, true));
      open(target.path, session.id, true); setDrawer(false);
    } catch (error) {
      if (generation !== pageGeneration.current) return;
      if (error.status && error.status < 500) createRequest.current = null;
      if (accessDenied(error)) restricted(error);
      else if (first) setStartError(error.message);
      else setError(error.message);
    } finally { createBusy.current = false; setCreating(false); }
  };
  const page = pageGeneration.current;
  const session = current.session;
  const selectTool = (tool, push = true, url = "") => {
    if (tool !== current.tool || !push) {
      const id = crypto.randomUUID();
      openBrowserRequest.current = {id, url};
      navigate({...current, tool, displayID:id}, push);
    }
    setDrawer(false);
  };
  const openChatLink = useCallback(url => openWeb(url, next => selectTool("browser", true, next)), [openWeb, current]);
  const goTool = (tool, fields = {}, push = true) => {
    browserControls.current?.close();
    navigate({tool, displayID:"", project:current.project, session:"", terminal:"", path:"", ...fields}, push);
    setDrawer(false);
  };
  const chooseTool = (tool) => ["terminal", "files", "environment"].includes(tool) ? goTool(tool) : selectTool(tool);
  const goHome = () => { open(current.project || project?.path || ""); setDrawer(false); };
  const leaveDisplay = () => {
    browserControls.current?.close();
    open(current.project, session);
    setDrawer(!openBrowserRequest.current?.url);
  };
  const exitWorkspace = () => {
    if (current.displayID) leaveDisplay();
    return deviceCommand("home");
  };
  const codeNavigation = <CodeNavigation catalog={catalog} project={project} current={session}
    creating={creating || actionBusy} onAction={chooseSessionAction} onProject={path => open(path)} onNew={() => start(project)}
    onSession={(path, id) => {open(path, id, true); setDrawer(false);}} />;
  const leaveSettings = () => {
    if (current.tool === "archived") goTool("settings");
    else { open(current.project); setDrawer(true); }
  };
  useEffect(() => {
    const openArchives = () => goTool("archived");
    window.addEventListener("cage-open-archives", openArchives);
    return () => window.removeEventListener("cage-open-archives", openArchives);
  }, [current.project]);
  const edge = useRef(null);
  const swipe = phoneWorkspace && edgeSwipe && !drawer && !docked && !current.displayID && !(current.tool === "terminal" && current.terminal) ? {
    onTouchStart: (event) => { const t = event.touches[0]; edge.current = t.clientX < 22 ? { x: t.clientX, y: t.clientY } : null; },
    onTouchMove: (event) => {
      const start = edge.current, t = event.touches[0];
      if (!start) return;
      if (Math.abs(t.clientY - start.y) > 40) { edge.current = null; return; }
      if (t.clientX - start.x > 56) { edge.current = null; haptic("light"); setDrawer(true); }
    },
  } : {};
  return <main {...swipe} className={["mobile-app", phoneWorkspace && "phone-workspace", nativePhone && "native-phone", webPhone && "web-phone", docked && "docked", current.tool === "terminal" && current.terminal && "immersive"].filter(Boolean).join(" ")}>
    <header className="topbar workspace-topbar">
      {phoneWorkspace
        ? <button type="button" className="icon-button menu-button" aria-haspopup="dialog" aria-expanded={drawer} aria-label="展开侧栏"
          onClick={() => setDrawer(true)}><Menu size={21} strokeWidth={1.8} /></button>
        : <a className="icon-button" href="/" aria-label="返回工作台"><Logo className="brand-mark" /></a>}
      {phoneWorkspace && (current.tool === "browser" || current.tool === "claude")
        ? <div className="workspace-address-slot" ref={setAddressSlot} />
        : <div className="topbar-title" ref={setTitleSlot}>{!(current.tool === "code" && session) && <span className="topbar-title-text">{
          current.tool === "terminal" ? "终端" : current.tool === "files" ? "文件" : current.tool === "environment" ? "环境"
            : current.tool === "settings" ? "设置" : current.tool === "archived" ? "已归档会话" : current.tool === "desktop" ? "Claude Desktop"
              : <><Logo className="title-logo" />Super Cage</>}</span>}</div>}
      <div className="top-actions">{phoneWorkspace
        ? <button type="button" className="icon-button" aria-label="新对话" title="新对话" onClick={goHome}
          disabled={current.tool === "code" && !session}><SquarePen size={19} strokeWidth={1.8} /></button>
        : <div className="connection-host"><Monitor size={16} /><span>{catalog?.host || "连接电脑"}</span></div>}</div>
    </header>
    {gate ? <Notice onRetry={refreshAll}>{gate}</Notice> : !catalog
      ? <section className="page-scroll">{error ? <Notice onRetry={refreshAll}>{error}</Notice> : <Empty icon={LoaderCircle} title="正在读取项目…" />}</section>
      : current.tool === "settings" || current.tool === "archived"
        ? <section className="page-scroll mobile-session-settings" aria-label="会话设置">
          <button className="action" onClick={leaveSettings}><ArrowLeft size={17} />{current.tool === "archived" ? "返回设置" : "返回会话"}</button>
          {current.tool === "archived" ? <ArchivedSessions request={request} ready={catalog.ready}
            onRestored={id => {archivedSessions.current.delete(id); refreshAll();}} />
            : <><h1>设置</h1><button className="action secondary" onClick={() => goTool("archived")}><Archive size={18} />已归档会话</button></>}
        </section>
      : current.displayID
        ? <RemoteDisplay controls={browserControls} key={current.displayID} id={current.displayID} tool={current.tool} addressSlot={addressSlot}
          start={openBrowserRequest.current?.id === current.displayID} initialURL={openBrowserRequest.current?.url || ""} visible={visible}
          onBack={leaveDisplay} onReopen={() => selectTool(current.tool, false, openBrowserRequest.current?.url)} />
      : current.tool === "environment"
        ? <EnvironmentView env={env} onDenied={restricted} />
      : current.tool === "terminal"
        ? <TerminalsView catalog={catalog} project={project} onProject={path => goTool("terminal", {project:path}, false)} terminalID={current.terminal}
          visible={visible} onDenied={restricted} onOpen={id => { if (page === pageGeneration.current) goTool("terminal", {terminal:id}); }}
          onBack={() => history.state?.cageCLI?.terminal ? history.back() : goTool("terminal", {}, false)} />
      : current.tool === "files"
        ? <FilesView catalog={catalog} project={project} folder={current.folder} visible={visible} onDenied={restricted} path={current.path}
          onProject={project => goTool("files", {project}, false)}
          onBrowse={(folder, path, push) => goTool("files", {project:project.path, folder, path}, push)} />
      : session
        ? <Chat key={session} id={session} drafts={drafts.current} ready={catalog.ready} visible={visible} refresh={refresh} titleSlot={titleSlot} catalog={catalog}
          onOpenWeb={openChatLink} onDenied={restricted} onMissing={missingSession} onSnapshot={updateSession} onBack={phoneWorkspace ? undefined : () => open(current.project)} />
      : phoneWorkspace
        ? <Home catalog={catalog} project={project} onProject={path => open(path)} provider={provider} onProvider={setProvider}
          creating={creating} startError={startError} onStart={({project:target, provider:kind, text}) => start(target, {provider:kind, text})}
          onSession={(path, id) => open(path, id, true)} onTool={chooseTool} environment={env.status}
          onEnvironment={() => goTool("environment")} serverVM={serverVM} />
        : <section className="page-scroll">{error && <Notice onRetry={refreshAll}>{error}</Notice>}{codeNavigation}</section>}
    {phoneWorkspace && <WorkspaceDrawer open={drawer || docked} docked={docked} active={current.tool === "code" && !session ? "home" : current.tool} name={serverVM ? device?.name || catalog?.host : catalog?.host || device?.name}
      tools={serverVM ? [] : workspaceTools} coreTools={workspaceCoreTools} envTone={envTone} onHome={goHome}
      onClose={() => setDrawer(false)} onTool={chooseTool} onSettings={() => goTool("settings")} nativePhone={nativePhone} onExit={exitWorkspace}>
      {error && <Notice onRetry={refreshAll}>{error}</Notice>}
      {gate ? <Notice onRetry={refreshAll}>{gate}</Notice> : <ProjectTree catalog={catalog} projectPath={current.project}
        sessionID={current.tool === "code" ? session : ""} creating={creating || actionBusy} onNew={start} onAction={chooseSessionAction}
        onSession={(path,id) => {open(path,id,true); setDrawer(false);}} expanded={expanded}
        toggle={(path,next) => setExpanded(previous => new Map(previous).set(path,next))}
        emptyHint={serverVM ? "请先在网页工作台打开项目。" : undefined} />}
    </WorkspaceDrawer>}
    {earlierSession && <EarlierSheet session={earlierSession} onClose={() => setEarlierSession(null)} onSeparated={refreshAll} />}
    {sessionAction && <SessionActionDialog key={sessionAction.kind + sessionAction.session.id} action={sessionAction} busy={actionBusy}
      error={sessionActionError} onCancel={() => setSessionAction(null)} onSubmit={body => mutateSession(sessionAction.kind, sessionAction.session, body)}/>}
  </main>;
}

function Chat({ id, drafts, ready, visible, refresh, onOpenWeb, onDenied, onMissing, onSnapshot, onBack, titleSlot }) {
  const [session, setSession] = useState(null);
  const [readError, setReadError] = useState("");
  const [connectionError, setConnectionError] = useState("");
  const [actionError, setActionError] = useState("");
  const [readProgress, setReadProgress] = useState("");
  const [connectionProgress, setConnectionProgress] = useState("");
  const [sendProgress, setSendProgress] = useState("");
  const [confirming, setConfirming] = useState(false);
  const [draft, setDraft] = useState(() => drafts.get(id)?.text || "");
  const [busy, setBusy] = useState(false);
  const [uncertain, setUncertain] = useState(() => !!drafts.get(id)?.pending);
  const [reload, setReload] = useState(0);
  const [approvalFeedback, setApprovalFeedback] = useState(null);
  const [tasksOpen, setTasksOpen] = useState(false);
  const [earlierOpen, setEarlierOpen] = useState(false);
  const checkApproval = useRef(null);
  const readFailures = useRef(0);
  const holdRefused = useRef(false);
  const live = useRef(true);
  const latest = useRef(null);
  const submission = useRef(drafts.get(id)?.pending || null);
  const actionBusy = useRef(false);
  const transcript = useRef(null);
  const transcriptContext = useMemo(() => ({sessionID:id, openWeb:onOpenWeb}), [id, onOpenWeb]);
  const follow = useRef(true);
  const last = session?.turns?.at(-1);
  const running = active(last?.status);
  const codex = session?.provider === "codex";
  const assistant = codex ? "Codex" : "Claude Code";
  const attachments = useAttachments(session?.workspace || "");
  const clearAttachments = attachments.clear;
  const autoSend = useRef(!!drafts.get(id)?.auto);
  const [away, setAway] = useState(false);
  useEffect(() => {
    live.current = true;
    return () => { live.current = false; };
  }, []);
  const accept = useCallback((snapshot, expectedGeneration) => {
    if (!live.current || snapshot?.id !== id) return;
    const current = latest.current;
    if (current && snapshot.generation !== current.generation && expectedGeneration !== current.generation) return;
    if (submission.current && (snapshot.acknowledged_request_id === submission.current.request_id || snapshot.turns?.some((turn) => turn.id === submission.current.request_id))) {
      clearAttachments(snapshot.workspace); drafts.delete(id); submission.current = null; setUncertain(false); setDraft(""); setActionError(""); setSendProgress("");
    }
    if (current && snapshot.generation === current.generation && snapshot.revision < current.revision) return;
    latest.current = snapshot; setSession(snapshot); onSnapshot(snapshot);
    const pending = snapshot.turns?.at(-1)?.approval?.id;
    if (checkApproval.current && pending !== checkApproval.current.id) checkApproval.current = null;
    setApprovalFeedback((old) => old?.id === pending ? old : null);
  }, [id, drafts, onSnapshot, clearAttachments]);
  const fetchSession = useCallback(async (signal, incremental) => {
    const checking = checkApproval.current;
    const generation = latest.current?.generation;
    const incrementalRead = incremental && !checking && latest.current;
    // Held while unchanged (wait=25) on a server that holds reads; the
    // 1 s / 4 s polling otherwise, and after a 400/404 to the held form.
    const wait = incrementalRead && sessionHold.supported && !holdRefused.current ? HOLD_SECONDS : 0;
    const after = incrementalRead ? "?after=" + encodeURIComponent(latest.current.revision)
      + (generation ? "&epoch=" + encodeURIComponent(generation) : "") + (wait ? "&wait=" + wait : "") : "";
    const started = Date.now();
    // A read that never answers is dropped and retried like a lost connection.
    const deadline = requestDeadline(signal, requestDeadlineMs(wait));
    try {
      const snapshot = await request(sessionPath(id) + after, { signal: deadline.signal });
      if (signal.aborted || !live.current) return;
      if (snapshot) accept(snapshot, generation);
      if (snapshot && checking && checkApproval.current === checking && latest.current?.turns?.at(-1)?.approval?.id === checking.id) {
        checkApproval.current = null;
        setApprovalFeedback({ id: checking.id, message: "主机仍在等待这次审批。请核对参数后再次选择。" });
      }
      setReadError("");
      readFailures.current = 0; setReadProgress("");
      const interval = active(latest.current?.turns?.at(-1)?.status) || latest.current?.tasks ? 1000 : 4000;
      if (!wait) return interval;
      const elapsed = Date.now() - started;
      // A 204 well before the wait elapsed was not held: the usual interval.
      if (!snapshot && elapsed < wait * 1000 - MIN_SPACING_MS) return interval;
      return Math.max(0, MIN_SPACING_MS - elapsed);
    } catch (error) {
      if (signal.aborted || !live.current) return;
      // Refused (or the session is gone): ask again without the wait, which also tells the two apart.
      if (wait && (error.status === 400 || error.status === 404)) { holdRefused.current = true; return Math.max(0, MIN_SPACING_MS - (Date.now() - started)); }
      if (accessDenied(error)) onDenied(error); else if (error.status === 404 || error.status === 410) onMissing();
      else if (retryableSessionError(error) && ++readFailures.current <= sessionRetryLimit) {
        setReadError(""); setReadProgress(`${sessionFailureMessage(error)} 正在自动重连（${readFailures.current}/${sessionRetryLimit}）…`);
        return sessionRetryDelay(readFailures.current);
      } else {
        setReadProgress("");
        setReadError(sessionFailureMessage(error) + (retryableSessionError(error) ? " 已自动重连5次，仍未恢复。可以稍后再次连接。" : ""));
      }
      return null;
    } finally {
      deadline.done();
    }
  }, [id, accept, onDenied, onMissing]);
  useEffect(() => {
    if (!visible || uncertain) return;
    const controller = new AbortController();
    let timer, incremental = false;
    const poll = async () => {
      const delay = await fetchSession(controller.signal, incremental);
      incremental = true;
      if (!controller.signal.aborted && delay != null) timer = setTimeout(poll, delay);
    };
    void poll();
    return () => { clearTimeout(timer); controller.abort(); };
  }, [fetchSession, visible, refresh, reload, uncertain]);
  useEffect(() => {
    if (!uncertain || !visible || !ready) return;
    const controller = new AbortController();
    setConfirming(true); setActionError(""); setReadError(""); setReadProgress("");
    const recovering = recoverPendingMessage({
      signal:controller.signal, pending:() => submission.current,
      progress:attempt => setSendProgress(`正在重连并确认消息是否送达（${attempt}/${sessionRetryLimit}）…`),
      read:async () => {
        const generation = latest.current?.generation;
        const snapshot = await request(sessionPath(id), {signal:controller.signal});
        if (!controller.signal.aborted) { accept(snapshot, generation); setReadError(""); setReadProgress(""); readFailures.current = 0; }
        return latest.current;
      },
      send:async message => {
        const generation = latest.current?.generation;
        const snapshot = await request(sessionPath(id) + "/messages", {body:message, signal:controller.signal});
        if (!controller.signal.aborted) accept(snapshot, generation);
      },
    });
    void recovering.then(confirmed => {
      if (!controller.signal.aborted && !confirmed) setActionError("消息是否送达仍未确认。已自动重连5次，原消息已保留。再次连接后会继续确认，避免重复执行。");
    }).catch(error => {
      if (controller.signal.aborted) return;
      if (accessDenied(error)) onDenied(error); else if ([404,410].includes(error.status)) onMissing(); else setActionError(sessionFailureMessage(error));
    }).finally(() => { if (!controller.signal.aborted) { setConfirming(false); setSendProgress(""); } });
    return () => { controller.abort(); setConfirming(false); setSendProgress(""); };
  }, [id, uncertain, visible, ready, accept, onDenied, onMissing, reload]);
  const needsConnection = ready && visible && session?.terminal_available && session.can_send === false;
  useEffect(() => {
    if (!needsConnection) { setConnectionError(""); setConnectionProgress(""); return; }
    setConnectionError("");
    const controller = new AbortController();
    let timer;
    let started = Date.now();
    let failures = 0;
    const connect = async () => {
      let delay = 1000;
      try {
        const generation = latest.current?.generation;
        const snapshot = await request(sessionPath(id) + "/open", { body: {automatic:true}, signal:controller.signal });
        if (controller.signal.aborted) return;
        if (snapshot) accept(snapshot, generation);
        failures = 0; setConnectionProgress("");
        if (snapshot?.can_send) return;
        if (snapshot?.connection_waiting) started = Date.now();
        if (!snapshot?.connection_waiting && Date.now() - started > 60000) {
          setConnectionError("会话连接暂未就绪，请重试。");
          return;
        }
      } catch (error) {
        if (controller.signal.aborted) return;
        if (accessDenied(error)) { onDenied(error); return; }
        if (retryableSessionError(error) && ++failures <= sessionRetryLimit) {
          setConnectionProgress(`正在恢复会话连接（${failures}/${sessionRetryLimit}）…`);
          delay = sessionRetryDelay(failures);
        } else if (error.status !== 409 || Date.now() - started > 60000) {
          setConnectionProgress("");
          setConnectionError(sessionFailureMessage(error) + (retryableSessionError(error) ? " 已自动重连5次，可以稍后再次连接。" : "")); return;
        }
      }
      timer = setTimeout(connect, delay);
    };
    void connect();
    return () => { controller.abort(); clearTimeout(timer); };
  }, [id, needsConnection, accept, onDenied, reload]);
  useEffect(() => {
    if (follow.current && transcript.current) transcript.current.scrollTop = transcript.current.scrollHeight;
  }, [session?.revision]);
  const send = async (event) => {
    event?.preventDefault();
    const attached = attachments.items.some(item => item.status === "done");
    if (actionBusy.current || confirming || readProgress || readError || running || !ready || !session || session.single_turn || session.can_send === false || attachments.uploading || (!draft.trim() && !attached && !submission.current)) return;
    actionBusy.current = true; setBusy(true); setActionError("");
    setSendProgress("正在发送消息…");
    try {
      follow.current = true;
      const generation = latest.current?.generation;
      if (!submission.current) {
        submission.current = { request_id: crypto.randomUUID(), text: (draft.trim() || "请查看附件。") + attachments.suffix() };
      }
      drafts.set(id, {text:draft, pending:submission.current});
      const snapshot = await request(sessionPath(id) + "/messages", { body: submission.current });
      if (live.current) { accept(snapshot, generation); setReload(n => n + 1); }
    } catch (error) {
      if (!live.current) return;
      if (accessDenied(error)) onDenied(error);
      else if (submission.current) {
        const unknown = !error.status || error.status >= 500;
        if (!unknown) {submission.current = null; drafts.set(id, {text:draft});}
        setUncertain(unknown); setActionError(unknown ? "" : error.message);
        if (!unknown) setSendProgress("");
        if (unknown) setReload((n) => n + 1);
      }
    } finally { actionBusy.current = false; if (live.current) setBusy(false); }
  };
  useEffect(() => {
    if (!autoSend.current || !session || !ready || session.can_send === false || session.single_turn || running || confirming || uncertain || !draft.trim()) return;
    autoSend.current = false;
    drafts.set(id, {text:draft});
    void send();
  });
  const stop = async () => {
    if (actionBusy.current || last?.status !== "running") return;
    actionBusy.current = true; setBusy(true); setActionError("");
    const generation = latest.current?.generation;
    try { accept(await request(sessionPath(id) + "/stop", { body: { request_id: last.id } }), generation); }
    catch (error) {
      if (!live.current) return;
      if (accessDenied(error)) onDenied(error);
      else { setActionError(error.message); setReload((n) => n + 1); }
    } finally { actionBusy.current = false; if (live.current) setBusy(false); }
  };
  const retry = useCallback(() => { readFailures.current = 0; setReadError(""); setConnectionError(""); setReload((n) => n + 1); }, []);
  const decide = useCallback(async (turnId, approvalId, allow) => {
    const turn = latest.current?.turns?.at(-1);
    if (actionBusy.current || checkApproval.current?.id === approvalId || turn?.id !== turnId || turn?.status !== "running" || turn.approval?.id !== approvalId) return;
    actionBusy.current = true; setBusy(true); setApprovalFeedback(null); haptic(allow ? "success" : "light");
    try {
      const generation = latest.current?.generation;
      accept(await request(sessionPath(id) + "/approval", { body: { request_id: turnId, approval_id: approvalId, allow } }), generation);
    } catch (error) {
      if (!live.current) return;
      if (accessDenied(error)) onDenied(error);
      else if (latest.current?.turns?.at(-1)?.approval?.id === approvalId) {
        const checking = { id: approvalId, checking: true, message: error.status === 409 ? "这次请求的状态已变化，正在重新读取。" : "审批结果尚未确认，正在重新读取主机状态。" };
        checkApproval.current = checking; setApprovalFeedback(checking); retry();
      }
    } finally { actionBusy.current = false; if (live.current) setBusy(false); }
  }, [id, accept, onDenied, retry]);
  return <>
    {titleSlot ? createPortal(<span className="topbar-title-text chat-title"><span className="chat-title-name">{session?.title || assistant + " 会话"}</span>
      {session && <Status value={last?.status} awaitingApproval={last?.status === "running" && last.approval}><TaskCount session={session} /></Status>}</span>, titleSlot)
      : <section className="chat-header">
        <div className="title-line">{onBack && <button type="button" className="icon-button" aria-label="返回会话列表" onClick={onBack}><ArrowLeft size={18} /></button>}<h1>{session?.title || assistant + " 会话"}</h1>{session && <Status value={last?.status} awaitingApproval={last?.status === "running" && last.approval}><TaskCount session={session} /></Status>}</div>
        {session && <p className="note">{session.workspace}</p>}
      </section>}
    {!uncertain && (readError || connectionError) && <Notice onRetry={retry} label="再次连接">{readError || connectionError}</Notice>}
    {session && !codex && <SessionAccount id={id} request={request} onChanged={()=>setReload(n=>n+1)} compact />}
    {session && !codex && earlierCount(session) > 0 && <button type="button" className="earlier-entry" onClick={() => setEarlierOpen(true)}>
      <History size={14} aria-hidden="true" />清除前的对话 · {earlierCount(session)}</button>}
    {(sendProgress || connectionProgress || readProgress) && <p className="note" role="status">{sendProgress || connectionProgress || readProgress}</p>}
    {session?.connection_notice && <Notice>{session.connection_notice}</Notice>}
    {session?.history_truncated && <p className="note">手机显示的历史已截断，完整内容保存在电脑 {assistant} 中。</p>}
    {away && <button type="button" className="jump-latest" aria-label="回到最新消息" onClick={() => { follow.current = true; setAway(false); transcript.current?.scrollTo({ top: transcript.current.scrollHeight, behavior: "smooth" }); }}><ArrowDown size={18} /></button>}
    <section className="transcript" ref={transcript} aria-label="会话消息" onScroll={(e) => {
      const box = e.currentTarget; follow.current = box.scrollHeight - box.scrollTop - box.clientHeight < 64;
      if (away === follow.current) setAway(!follow.current);
    }}>
      {!session && !readError && <Empty icon={LoaderCircle} title="正在读取会话…" />}
      {session && <p className="chat-meta"><ProviderBadge provider={session.provider} />{session.workspace}</p>}
      {session && !session.turns?.length && <div className="empty-art"><Doodle name="chat" className="empty-doodle" /><p>{draft.trim() && autoSend.current ? "正在连接 " + assistant + "，连接后自动发送…" : "发送第一条消息，" + assistant + " 会在这个项目里处理。"}</p></div>}
      <TranscriptContext.Provider value={transcriptContext}>
        <Conversation turns={session?.turns} busy={busy} approvalFeedback={approvalFeedback} decide={decide} setTasksOpen={setTasksOpen} />
      </TranscriptContext.Provider>
    </section>
    <div className="compose">
      <TaskStrip session={session} onOpen={() => setTasksOpen(true)} />
      {actionError && <Notice onRetry={uncertain ? retry : undefined} label="再次连接">{actionError}</Notice>}
      {session?.single_turn && <p className="note">当前凭据或路由只能验证本轮。请返回会话列表，新建会话后继续。</p>}
      {!ready && <p className="note">环境没有运行。打开侧栏里的「环境」启动后即可继续。</p>}
      <Composer value={draft} placeholder={"给 " + assistant + " 发消息"} attachments={attachments}
        disabled={!session || session.single_turn || !ready || uncertain || busy}
        onChange={(value) => { if (value) drafts.set(id, {text:value}); else drafts.delete(id); setDraft(value); }}
        onSubmit={() => void send()} running={running} stopping={last?.status === "stopping"} onStop={stop} busy={busy}
        canSend={!(busy || uncertain || confirming || !!readProgress || !!readError || !ready || !session || session.single_turn || session.can_send === false || attachments.uploading || (!draft.trim() && !attachments.items.some(item => item.status === "done")))} />
    </div>
    {tasksOpen && <TaskSheet session={session} onClose={() => setTasksOpen(false)} />}
    {earlierOpen && session && <EarlierSheet session={session} onClose={() => setEarlierOpen(false)} />}
  </>;
}

// Draft keystrokes and attachment progress leave the transcript untouched.
const Conversation = React.memo(function Conversation({ turns, busy, approvalFeedback, decide, setTasksOpen }) {
  const last = turns?.at(-1);
  return (
    <>{turns?.map((turn) => <React.Fragment key={turn.id}>
      <article className="message user" aria-label="你的消息"><MessageBody text={turn.prompt} /></article>
      <article className="message" aria-label="回复">
        <ToolActivity tools={turn.tools} onTasks={() => setTasksOpen(true)} />
        {turn.text && <MessageBody text={turn.text} />}
        {turn.truncated && <p className="note">本轮输出超过记录上限，仅显示已保存的部分。</p>}
        {!turn.text && !turn.approval && active(turn.status) && <Thinking />}
        {turn.id === last.id && turn.status === "running" && turn.approval?.id && <Approval
          key={turn.approval.id} approval={turn.approval} busy={busy} feedback={approvalFeedback?.id === turn.approval.id ? approvalFeedback : null}
          onDecide={(allow) => decide(turn.id, turn.approval.id, allow)} />}
        {turn.error && <div className="turn-error">{turn.error}</div>}
        {turn.denied_tools?.length > 0 && <div className="turn-tools">以下工具需要授权，本次调用已拒绝。<span>{turn.denied_tools.join("、")}</span></div>}
        {["failed", "interrupted", "stopped"].includes(turn.status) && <p className="note">{labels[turn.status]}</p>}
        {turn.text && !active(turn.status) && <MessageActions text={turn.text} />}
      </article>
    </React.Fragment>)}</>
  );
});

function Thinking() {
  return <p className="thinking" role="status"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 2.6c.7 4.6 2.6 6.6 7.2 7.4-4.6.8-6.5 2.8-7.2 7.5-.7-4.7-2.7-6.7-7.4-7.5 4.7-.8 6.7-2.8 7.4-7.4z" /></svg>正在思考…</p>;
}

function MessageActions({ text }) {
  const [status, setStatus] = useState("");
  const timer = useRef(null);
  useEffect(() => () => clearTimeout(timer.current), []);
  const copy = async () => {
    const ok = await copyReply(text);
    clearTimeout(timer.current);
    if (!ok) { setStatus("复制失败，请选中文字手动复制。"); return; }
    haptic("light"); setStatus("已复制");
    timer.current = setTimeout(() => setStatus(""), 1600);
  };
  const copied = status === "已复制";
  return <div className="message-actions">
    <button type="button" aria-label={copied ? "已复制" : "复制回复"} onClick={copy}>{copied ? <Check size={15} /> : <Copy size={15} />}{copied ? "已复制" : "复制"}</button>
    {status && !copied && <span role="alert">{status}</span>}
  </div>;
}

function Approval({ approval, busy, feedback, onDecide }) {
  let input = null;
  if (approval.input && typeof approval.input === "object" && !Array.isArray(approval.input)) {
    try {
      // Keep direction-control characters visible when reviewing command text.
      input = JSON.stringify(approval.input, null, 2).replace(/[\u061c\u200e\u200f\u202a-\u202e\u2066-\u2069]/g, c => "\\u" + c.charCodeAt(0).toString(16).padStart(4, "0"));
    } catch { /* An unreadable argument object cannot be approved. */ }
  }
  return <section className="approval" aria-label="工具审批">
    <h2>允许使用 {approval.tool}？</h2>
    {input === null ? <p className="note">无法显示完整参数，请拒绝或重新读取。</p>
      : <pre tabIndex={0} aria-label={approval.preview ? "工具参数预览" : "完整工具参数"}>{input}</pre>}
    {approval.preview && <p className="note">参数预览由 Claude Code 提供。若显示省略内容，请在电脑查看完整参数后处理。</p>}
    {feedback && <p className="note" role="status">{feedback.message}</p>}
    <div className="approval-actions">
      <button type="button" className="action secondary" disabled={busy || feedback?.checking} onClick={() => onDecide(false)}>拒绝</button>
      <button type="button" className="action primary" disabled={busy || feedback?.checking || input === null} onClick={() => onDecide(true)}>允许一次</button>
    </div>
  </section>;
}

createRoot(document.getElementById("root")).render(<><IconHints focusVisibleOnly={webPhone} /><App /></>);
