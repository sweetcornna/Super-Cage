import React, { useEffect, useRef, useState } from "react";
import { KeyRound } from "lucide-react";
import { api } from "./api";
import { vaultPollActive } from "./idle-poll.mjs";
import { useWindowVisibility } from "./window-visibility";
import "./password-vault.css";

const emptyBrowser = { available: false, entries: [], candidates: [] };
export function usePasswordVault(ready, tab, browserVisible = true) {
  const windowVisible = useWindowVisibility();
  const active = vaultPollActive({ ready, tab, browserVisible, windowVisible });
  const [state, setState] = useState(emptyBrowser);
  const refresh = useRef(null);
  useEffect(() => {
    setState(emptyBrowser);
  }, [ready, tab]);
  useEffect(() => {
    if (!active) return;
    let timer, controller, last;
    const poll = async () => {
      controller?.abort();
      controller = new AbortController();
      const { signal } = controller;
      clearTimeout(timer);
      try {
        const value = await api("/vault/browser", { action: "status", tab }, undefined, {}, { signal });
        if (signal.aborted) return;
        const snapshot = JSON.stringify(value);
        if (snapshot !== last) setState({ ...emptyBrowser, ...value, tab });
        last = snapshot;
      } catch (error) {
        if (signal.aborted) return;
        last = undefined;
        setState(previous => previous.message === error.message ? previous : { ...emptyBrowser, message: error.message });
      }
      timer = setTimeout(poll, 2000);
    };
    refresh.current = () => { last = undefined; return poll(); };
    void poll();
    return () => { controller.abort(); clearTimeout(timer); refresh.current = null; };
  }, [ready, tab, active]);
  const act = async input => {
    await api("/vault/browser", input);
    if (input.candidate) setState(previous => ({ ...previous, candidates: previous.candidates.filter(value => value.id !== input.candidate) }));
    await refresh.current?.();
  };
  return { state, act };
}

export function BrowserVaultBar({ tab, vault, onManage, ready, menu = false }) {
  const [open, setOpen] = useState(false), [busy, setBusy] = useState(false), [message, setMessage] = useState("");
  const { state, act } = vault;
  const entries = state.tab === tab.id ? state.entries : [];
  const candidate = state.candidates.find(value => value.tab === tab.id);
  useEffect(() => { setOpen(false); setMessage(""); }, [tab.id, tab.url]);
  const run = async (input, success) => {
    setBusy(true); setMessage("");
    try { await act(input); setMessage(success); }
    catch (error) { setMessage(error.message); }
    finally { setBusy(false); }
  };
  return <div className="vault-browser" onKeyDown={event => {
    if (event.key === "Escape" && open) { event.stopPropagation(); setOpen(false); event.currentTarget.querySelector("button").focus(); }
  }}>
    <div className="vault-browser-heading">
      <button className={menu ? "browser-menu-item" : "text-button"} role={menu ? "menuitem" : undefined}
        aria-expanded={open} onClick={() => setOpen(!open)}>
        <KeyRound size={16} /><span>密码{entries.length ? ` · ${entries.length} 个账号` : ""}</span>
      </button>
      {message && <span role="status">{message}</span>}
    </div>
    {candidate && <div className="vault-save" role="region" aria-label="保存网站密码">
      <div><strong>{candidate.update ? "更新此账号的密码？" : "保存此账号密码？"}</strong>
        <span>{candidate.origin} · {candidate.username || "未填写用户名"}</span>
        <small>请确认网站登录成功后保存。</small></div>
      <div className="vault-actions">
        <button className="primary" disabled={busy} onClick={() => run({ action: "save", candidate: candidate.id }, "密码已保存")}>{candidate.update ? "更新密码" : "保存密码"}</button>
        <button disabled={busy} onClick={() => run({ action: "dismiss", candidate: candidate.id }, "")}>暂不保存</button>
        <button className="text-button" disabled={busy} onClick={() => run({ action: "never", candidate: candidate.id }, "此网站不再提示保存")}>此网站不再提示</button>
      </div>
    </div>}
    {open && <div className="vault-picker" role="region" aria-label="当前网站的密码">
      <p>{state.origin && state.tab === tab.id ? state.origin : "在 HTTPS 网站的登录页选择账号填充"}</p>
      {!ready ? <p>启动环境后可填写网站密码。</p> : !state.available ? <p>{state.message || "正在连接浏览器密码功能…"}</p> :
        entries.length ? entries.map(entry => <button className="vault-account-choice" key={entry.id} disabled={busy}
          onClick={() => run({ action: "fill", tab: tab.id, id: entry.id, document: state.document }, "已填写，请在网页中提交登录")}>
          <span>{entry.username || "未填写用户名"}</span><span>填入账号密码</span>
        </button>) : <p>此网站尚未保存账号密码。</p>}
      <button className="text-button" onClick={onManage}>管理密码保险箱</button>
    </div>}
  </div>;
}
