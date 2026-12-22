import React, { useEffect, useRef, useState } from "react";
import { Plus, Search, ShieldCheck } from "lucide-react";
import { api, writeClipboard } from "./api";
import { EmptyState } from "./drawings";
import "./password-vault.css";

const newEntry = () => ({ origin: "", username: "", password: "" });
export function PasswordVaultSettings({ onConfirm, onDirty }) {
  const [store, setStore] = useState({ entries: [], blocked: [] });
  const [loading, setLoading] = useState(true), [busy, setBusy] = useState(false);
  const [search, setSearch] = useState(""), [draft, setDraft] = useState(null);
  const [verify, setVerify] = useState(null), [accountPassword, setAccountPassword] = useState("");
  const [revealed, setRevealed] = useState(null), [error, setError] = useState(""), [message, setMessage] = useState("");
  const alive = useRef(true);
  const reveal = useRef(null);
  const refresh = async () => {
    const data = await api("/vault");
    if (alive.current) setStore(data);
  };
  useEffect(() => {
    alive.current = true;
    refresh().catch(error => { if (alive.current) setError(error.message); }).finally(() => { if (alive.current) setLoading(false); });
    const clear = () => { reveal.current?.abort(); setRevealed(null); setAccountPassword(""); };
    window.addEventListener("blur", clear);
    document.addEventListener("visibilitychange", clear);
    return () => { alive.current = false; reveal.current?.abort(); window.removeEventListener("blur", clear); document.removeEventListener("visibilitychange", clear); };
  }, []);
  useEffect(() => { onDirty(Boolean(draft)); return () => onDirty(false); }, [draft, onDirty]);
  useEffect(() => {
    if (!revealed) return;
    const timer = setTimeout(() => setRevealed(null), 30000);
    return () => clearTimeout(timer);
  }, [revealed]);
  const run = async (input, success) => {
    setBusy(true); setError(""); setMessage("");
    try {
      if (input.action === "reveal") reveal.current = new AbortController();
      const result = await api("/vault", input, undefined, {}, { signal: reveal.current?.signal });
      if (!alive.current) return;
      if (input.action === "reveal") {
        if (verify.mode === "copy") { await writeClipboard(result.password); setMessage("密码已复制到本机剪贴板"); }
        else setRevealed({ id: input.id, password: result.password });
        setVerify(null);
      } else { setDraft(null); setRevealed(null); await refresh(); setMessage(success); }
    } catch (error) { if (alive.current && !reveal.current?.signal.aborted) setError(error.message); }
    finally { reveal.current = null; if (alive.current) { setBusy(false); setAccountPassword(""); } }
  };
  const askReveal = (entry, mode) => { setRevealed(null); setAccountPassword(""); setVerify({ entry, mode }); setError(""); };
  const entries = store.entries.filter(entry => `${entry.origin} ${entry.username}`.toLowerCase().includes(search.toLowerCase()));
  return <section className="vault-settings">
    <div className="section-title"><h3>密码保险箱</h3><p>账号密码加密保存在这台设备，随 Super Cage 一起解锁和锁定。</p></div>
    <div className="vault-note"><ShieldCheck size={17} /><span>查看或复制密码需要再次验证 Super Cage 账户密码。填充后由你提交登录。</span></div>
    {error && <p className="account-error" role="alert">{error}</p>}
    {message && <p role="status">{message}</p>}
    <div className="vault-toolbar"><label className="vault-search"><Search size={15} aria-hidden="true" /><span className="sr-only">搜索网站或账号</span>
      <input type="search" placeholder="搜索网站或账号" value={search} onChange={event => setSearch(event.target.value)} /></label>
      <button disabled={busy || Boolean(draft) || loading || Boolean(error && !store.entries.length)} onClick={() => { setDraft(newEntry()); setVerify(null); setRevealed(null); }}><Plus size={15} />添加密码</button></div>
    {draft && <form className="vault-editor" onSubmit={event => { event.preventDefault(); void run({ action: "save", entry: draft }, "密码记录已保存"); }}>
      <h4>{draft.id ? "编辑密码" : "添加密码"}</h4>
      <fieldset disabled={busy}>
        <label>网站地址<input type="url" required autoFocus placeholder="https://mail.example.com" value={draft.origin} onChange={event => setDraft({ ...draft, origin: event.target.value })} /></label>
        <label>账号或邮箱<input autoComplete="off" maxLength={1024} value={draft.username} onChange={event => setDraft({ ...draft, username: event.target.value })} /></label>
        <label>{draft.id ? "新密码（留空保留原密码）" : "网站密码"}<input type="password" autoComplete="new-password" required={!draft.id} maxLength={8192} value={draft.password || ""} onChange={event => setDraft({ ...draft, password: event.target.value })} /></label>
        <div className="vault-actions"><button className="primary" type="submit">保存记录</button><button type="button" onClick={() => setDraft(null)}>取消</button></div>
      </fieldset>
    </form>}
    {verify && <form className="vault-editor" onSubmit={event => { event.preventDefault(); void run({ action: "reveal", id: verify.entry.id, account_password: accountPassword }); }}>
      <h4>{verify.mode === "copy" ? "验证后复制密码" : "验证后查看密码"}</h4><p>{verify.entry.origin} · {verify.entry.username}</p>
      <label>Super Cage 账户密码<input type="password" autoComplete="off" autoFocus required maxLength={1024} value={accountPassword} onChange={event => setAccountPassword(event.target.value)} /></label>
      <div className="vault-actions"><button className="primary" disabled={busy} type="submit">验证并{verify.mode === "copy" ? "复制" : "查看"}</button>
        <button type="button" disabled={busy} onClick={() => { setVerify(null); setAccountPassword(""); }}>取消验证</button></div>
    </form>}
    {loading ? <p>正在读取密码保险箱…</p> : !entries.length ? <EmptyState className="vault-empty" drawing="key" title={search ? "没有找到匹配的账号" : "还没有保存密码"}>{search ? "换一个网站或账号的关键词试试。" : "网页登录后可以确认保存，也可以手动添加。"}</EmptyState> :
      <div className="vault-list">{entries.map(entry => <article className="vault-entry" key={entry.id}>
        <div><strong>{entry.origin}</strong><span>{entry.username || "未填写用户名"}</span></div>
        {revealed?.id === entry.id && <div className="vault-revealed"><output aria-label="已保存的网站密码">{revealed.password}</output><button onClick={() => setRevealed(null)}>隐藏密码</button></div>}
        <div className="vault-actions">
          <button disabled={busy || Boolean(draft)} onClick={() => askReveal(entry, "view")}>查看密码</button>
          <button disabled={busy || Boolean(draft)} onClick={() => askReveal(entry, "copy")}>复制密码</button>
          <button disabled={busy || Boolean(draft)} onClick={() => { setDraft({ ...entry, password: "" }); setVerify(null); setRevealed(null); }}>编辑</button>
          <button disabled={busy || Boolean(draft)} onClick={async () => { if (await onConfirm({ title: "删除此密码？", body: `${entry.origin} · ${entry.username || "未填写用户名"}。删除后无法恢复。`, confirm: "删除密码" })) await run({ action: "delete", id: entry.id }, "密码记录已删除"); }}>删除</button>
        </div>
      </article>)}</div>}
    {store.blocked.length > 0 && <section className="vault-blocked"><h4>不再提示保存的网站</h4>{store.blocked.map(origin => <div key={origin}><span>{origin}</span><button disabled={busy} onClick={() => run({ action: "unblock", origin }, "已恢复此网站的保存提示")}>恢复提示</button></div>)}</section>}
    <p className="footnote">目前支持 HTTPS 顶层网页的常见登录表单。密码不会同步到其他设备；备份时需同时保留本地账户文件与密码库。</p>
  </section>;
}
