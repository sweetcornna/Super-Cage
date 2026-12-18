import { base64ToBytes } from "../base64.mjs";
import React, { useEffect, useRef, useState } from "react";
import { ArrowLeft, Minus, Plus, X } from "lucide-react";
import { Terminal } from "../../.generated/xterm.mjs";
import { FitAddon } from "@xterm/addon-fit";
import { Unicode11Addon } from "@xterm/addon-unicode11";
import { WebLinksAddon } from "@xterm/addon-web-links";
import "@xterm/xterm/css/xterm.css";
import { terminals } from "./services.mjs";
import { accessDenied } from "./transport.mjs";
import { deviceCommand, haptic } from "./device-navigation.mjs";
import { openExternal } from "./web-shell.mjs";
import { Confirm } from "./sheet";
import { kindInfo } from "./terminals";
import { takeInput } from "../terminal-input-chunks.mjs";
import { attachTouchScroll } from "../terminal-touch-scroll.mjs";
import { answeredBytes, quietReplayAnswers } from "../terminal-replay-answers.mjs";

const light = { background: "#faf9f5", foreground: "#1f1e1d", cursor: "#d97757", cursorAccent: "#faf9f5", selectionBackground: "#e9d3c6",
  black: "#1f1e1d", red: "#b3261e", green: "#2e7d4f", yellow: "#8a5a00", blue: "#2f5d8a", magenta: "#8c3f72", cyan: "#2c6e6e", white: "#d9d4c7",
  brightBlack: "#6b655b", brightRed: "#d0483e", brightGreen: "#3f9a64", brightYellow: "#a87412", brightBlue: "#3f74a8", brightMagenta: "#a8558b", brightCyan: "#3a8a8a", brightWhite: "#f3efe5" };
const dark = { background: "#1f1e1d", foreground: "#f3efe5", cursor: "#d97757", cursorAccent: "#1f1e1d", selectionBackground: "#5a4034",
  black: "#2a2926", red: "#f2867c", green: "#7bc79a", yellow: "#e7c07b", blue: "#8fb5de", magenta: "#d79ac4", cyan: "#86c9c6", white: "#d9d4c7",
  brightBlack: "#7d776c", brightRed: "#ffa39a", brightGreen: "#98dcb2", brightYellow: "#f2d29a", brightBlue: "#acc9ea", brightMagenta: "#e6b5d6", brightCyan: "#a3dcd9", brightWhite: "#ffffff" };
const darkQuery = matchMedia("(prefers-color-scheme: dark)");
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

export default function TerminalScreen({ id, title, kind, ready, visible, onBack, onDenied }) {
  const host = useRef(null);
  const term = useRef(null);
  const after = useRef(0);
  const queue = useRef("");
  const sending = useRef(false);
  const alive = useRef(true);
  const ctrl = useRef(false);
  const lastSize = useRef("");
  const resend = useRef(null);
  const claim = useRef(null);
  const writer = useRef(null);
  const [ctrlOn, setCtrlOn] = useState(false);
  const [state, setState] = useState({ connecting: true, closed: false, exit: null, error: "" });
  const [fontSize, setFontSize] = useState(() => Math.min(20, Math.max(10, Number(localStorage.getItem("super-cage-terminal-font")) || 13)));
  const [actionError, setActionError] = useState("");
  const [closing, setClosing] = useState(false);
  const [askClose, setAskClose] = useState(false);

  const pump = async () => {
    if (sending.current) return;
    sending.current = true;
    while (alive.current && queue.current) {
      const chunk = takeInput(queue.current);
      queue.current = queue.current.slice(chunk.length);
      try {
        await terminals.input(id, chunk);
        if (alive.current) setActionError("");
      } catch (err) {
        if (!alive.current) break;
        if (err.status === 429) { queue.current = chunk + queue.current; await sleep(200); continue; }
        if (accessDenied(err)) onDenied?.(err);
        else setActionError(err.message);
        queue.current = "";
      }
    }
    sending.current = false;
  };
  const send = (data) => { if (!data) return; queue.current += data; void pump(); };

  useEffect(() => {
    alive.current = true;
    const t = new Terminal({ fontFamily: 'ui-monospace, "SF Mono", Menlo, monospace', fontSize, lineHeight: 1.12, cursorBlink: true,
      scrollback: 5000, theme: darkQuery.matches ? dark : light, allowProposedApi: true, macOptionIsMeta: true });
    const f = new FitAddon();
    t.loadAddon(f);
    // Wide characters (emoji) take two cells, as the programs count them.
    t.loadAddon(new Unicode11Addon());
    t.unicode.activeVersion = "11";
    t.loadAddon(new WebLinksAddon((event, uri) => { if (!deviceCommand("open-url", { url: uri })) openExternal(uri); }));
    t.open(host.current);
    // At the phone's size before the first output is drawn.
    try { f.fit(); } catch { /* not laid out yet */ }
    term.current = t;
    // A finger dragged over the terminal scrolls it as a wheel would.
    const stopTouch = attachTouchScroll(t, host.current);
    writer.current = quietReplayAnswers(t);
    const data = t.onData((value) => {
      if (writer.current?.stale(value)) return;
      if (ctrl.current && value.length === 1) {
        const code = value.toUpperCase().charCodeAt(0);
        ctrl.current = false; setCtrlOn(false);
        if (code >= 64 && code <= 95) { send(String.fromCharCode(code - 64)); return; }
      }
      send(value);
    });
    const binary = t.onBinary((value) => send(value));
    const theme = () => { t.options.theme = darkQuery.matches ? dark : light; };
    darkQuery.addEventListener("change", theme);
    let timer, sizedAt = 0;
    const sendSize = () => {
      clearTimeout(timer);
      if (t.cols < 2 || t.rows < 2) return;
      lastSize.current = t.cols + "x" + t.rows;
      sizedAt = Date.now();
      const size = lastSize.current;
      terminals.resize(id, t.cols, t.rows).catch(err => {
        if (!alive.current || lastSize.current !== size) return;
        lastSize.current = "";
        if (accessDenied(err)) onDenied?.(err);
        else setActionError(err.message);
      });
    };
    const resize = () => {
      try { f.fit(); } catch { return; }
      const size = t.cols + "x" + t.rows;
      if (size === lastSize.current || t.cols < 2 || t.rows < 2) return;
      clearTimeout(timer);
      timer = setTimeout(sendSize, 250);
    };
    // The terminal's size is the last viewer's that set it: a computer
    // showing it meanwhile may have changed it. Shown again or reconnected,
    // the phone sends its size even when it did not change.
    resend.current = () => { lastSize.current = ""; resize(); };
    // Typing on the phone makes its size the terminal's again, as typing on
    // the computer does there (the viewer that typed last decides the size).
    // At most every five seconds; a size the terminal has changes nothing.
    claim.current = () => {
      if (Date.now() - sizedAt < 5000) return;
      try { f.fit(); } catch { return; }
      sendSize();
    };
    const typing = host.current;
    typing.addEventListener("keydown", claim.current, true);
    typing.addEventListener("input", claim.current, true);
    const observer = new ResizeObserver(resize);
    observer.observe(host.current);
    window.visualViewport?.addEventListener("resize", resize);
    const frame = requestAnimationFrame(resize);
    return () => {
      alive.current = false; cancelAnimationFrame(frame); clearTimeout(timer); observer.disconnect();
      typing.removeEventListener("keydown", claim.current, true);
      typing.removeEventListener("input", claim.current, true);
      resend.current = claim.current = null; stopTouch(); writer.current.dispose(); writer.current = null;
      window.visualViewport?.removeEventListener("resize", resize);
      darkQuery.removeEventListener("change", theme);
      data.dispose(); binary.dispose(); t.dispose();
    };
  }, [id]);

  useEffect(() => {
    if (!term.current) return;
    term.current.options.fontSize = fontSize;
    localStorage.setItem("super-cage-terminal-font", String(fontSize));
    resend.current?.();
  }, [fontSize]);

  useEffect(() => {
    if (!visible || ready === false) return;
    const controller = new AbortController();
    let timer;
    const pause = ms => new Promise(resolve => { timer = setTimeout(resolve, ms); });
    (async () => {
      let failures = 0, missing = 0;
      resend.current?.();
      while (!controller.signal.aborted) {
        try {
          const from = after.current;
          const reply = await terminals.output(id, from, { signal: controller.signal });
          if (controller.signal.aborted) return;
          if (failures) resend.current?.();
          missing = 0;
          failures = 0;
          setState((s) => s.connecting || s.error || s.closed ? { ...s, connecting: false, closed: false, exit: null, error: "" } : s);
          if (reply) {
            if (reply.reset) term.current?.reset();
            // The modes the kept output was written in, when the server no
            // longer keeps the output that set them.
            if (reply.reset && typeof reply.state === "string" && reply.state) writer.current?.(new TextEncoder().encode(reply.state), Infinity);
            if (reply.data) {
              // A replay (this view's first read, or after a reset) may hold
              // queries answered when they were first shown.
              const bytes = base64ToBytes(reply.data);
              const replay = reply.reset || from === 0;
              writer.current?.(bytes, replay ? answeredBytes(reply.next - bytes.length, bytes.length, reply.answered) : 0);
            }
            after.current = reply.next;
            if (reply.closed) { setState((s) => ({ ...s, closed: true, exit: reply.exit_code ?? null })); return; }
          }
        } catch (err) {
          if (controller.signal.aborted) return;
          if (accessDenied(err)) { onDenied?.(err); return; }
          if (err.status === 404) {
            if (++missing <= 4) {
              await pause(750 * missing);
              continue;
            }
            setState((s) => ({ ...s, connecting: false, closed: true, error: "原终端已结束或不可用。若会话历史仍在，请从会话列表继续。" }));
            return;
          }
          failures++;
          setState((s) => ({ ...s, connecting: false, error: "连接中断，正在重新连接（" + failures + "）…" }));
          await pause(Math.min(1000 * failures, 5000));
        }
      }
    })();
    return () => { controller.abort(); clearTimeout(timer); };
  }, [id, ready, visible, onDenied]);

  useEffect(() => {
    term.current.options.disableStdin = state.closed;
    if (state.closed) queue.current = "";
  }, [state.closed]);

  const arrow = (dir) => send((term.current?.modes?.applicationCursorKeysMode ? "\x1bO" : "\x1b[") + dir);
  const keys = [
    ["Esc", () => send("\x1b")], ["Tab", () => send("\t")], ["Ctrl", null], ["^C", () => send("\x03")],
    ["↑", () => arrow("A")], ["↓", () => arrow("B")], ["←", () => arrow("D")], ["→", () => arrow("C")],
    ["/", () => send("/")], ["-", () => send("-")], ["|", () => send("|")], ["~", () => send("~")],
  ];
  const close = async () => {
    setClosing(true);
    try {
      await terminals.close(id);
      if (alive.current) { haptic("success"); onBack(); }
    } catch (err) {
      if (!alive.current) return;
      if (accessDenied(err)) onDenied?.(err);
      else setActionError(err.message);
    } finally {
      if (alive.current) { setClosing(false); setAskClose(false); }
    }
  };
  const Icon = kindInfo[kind]?.icon;
  return <section className="terminal-screen" aria-label={title || "终端"}>
    <header className="terminal-head">
      <button type="button" className="icon-button" aria-label="返回终端列表" onClick={onBack}><ArrowLeft size={19} /></button>
      <span className="terminal-title">{Icon && <Icon size={16} />}<strong>{title || "终端"}</strong>
        {state.closed ? <small className="chip off">已结束{state.exit != null ? " · " + state.exit : ""}</small> : state.error ? <small className="chip busy">重连中</small> : null}</span>
      <button type="button" className="icon-button" aria-label="缩小字号" onClick={() => setFontSize((n) => Math.max(10, n - 1))}><Minus size={17} /></button>
      <button type="button" className="icon-button" aria-label="放大字号" onClick={() => setFontSize((n) => Math.min(20, n + 1))}><Plus size={17} /></button>
      {!state.closed && <button type="button" className="icon-button" aria-label="关闭终端" onClick={() => setAskClose(true)}><X size={18} /></button>}
    </header>
    {(state.error || actionError) && <p className="terminal-status" role="status">{state.error || actionError}</p>}
    <div className="terminal-host" ref={host} onClick={() => term.current?.focus()} />
    {!state.closed && <div className="key-bar" role="toolbar" aria-label="快捷按键" onPointerDown={(e) => e.preventDefault()}>
      {keys.map(([label, action]) => <button key={label} type="button" aria-pressed={label === "Ctrl" ? ctrlOn : undefined}
        className={label === "Ctrl" && ctrlOn ? "on" : undefined}
        onClick={() => { haptic("light"); claim.current?.(); if (action) action(); else { ctrl.current = !ctrl.current; setCtrlOn(ctrl.current); } term.current?.focus(); }}>{label}</button>)}
    </div>}
    {askClose && <Confirm title="关闭这个终端？" confirm="关闭终端" danger busy={closing} onCancel={() => setAskClose(false)} onConfirm={close}>
      终端里正在运行的程序会结束。</Confirm>}
  </section>;
}
