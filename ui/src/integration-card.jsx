import React, { useState } from "react";
import { Check, ChevronDown, LoaderCircle, Play, RefreshCw, RotateCw, Square } from "lucide-react";
import { AgentIcon } from "./agent-icon";
import { InlineSelect } from "./inline-select";
import "./segmented.css";

// One action at a time: which one runs, how it failed, what it saved.
export function useCardActions(store, status, id) {
  const [submitting, setSubmitting] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const job = status?.job;
  const own = job?.kind?.startsWith(id + "-") ? job : null;
  const run = async (tag, action, done = "") => {
    setError("");
    setNotice("");
    setSubmitting(tag);
    try {
      const result = await action();
      if (done) setNotice(done);
      return result;
    } catch (e) {
      setError(e.message);
      return null;
    } finally {
      setSubmitting("");
    }
  };
  return {
    submitting, notice, setNotice, setError, run,
    busy: Boolean(job?.running) || Boolean(submitting),
    job: own?.running ? own.message || "正在处理…" : "",
    error: error || (!own?.running && own?.error) || store?.error || store?.serverError || "",
  };
}

// The icon turns into a spinner while this action runs.
export function ActionButton({ actions, tag, icon: Icon, disabled, children, ...props }) {
  return <button type="button" disabled={disabled || actions.busy} {...props}>
    {actions.submitting === tag ? <LoaderCircle size={14} className="spin" /> : <Icon size={14} />}
    {children}
  </button>;
}

// An integration is one row (name, state, what it is, switch) until opened.
export function IntegrationCard({ id, label, name, state, running, summary, switchLabel, checked, switchDisabled, onToggle,
  store, actions, open, onOpen, children }) {
  return (
    <section className={"integration-card" + (open ? " open" : "")} aria-label={label}>
      <div className="integration-row">
        <AgentIcon agentId={id} size={28} decorative />
        <button type="button" className="integration-summary" aria-expanded={open} onClick={onOpen}>
          <span className="integration-title">
            <strong>{name}</strong>
            {state && <span className={"integration-state" + (running ? " on" : "")}>{state}</span>}
          </span>
          <small>{summary}</small>
        </button>
        {open && <button type="button" className="icon-button" aria-label={"刷新 " + name + " 状态"} title="重新检测状态"
          disabled={actions.busy || store.loading} onClick={() => { actions.setError(""); void store.refresh(true); }}>
          <RefreshCw size={14} className={store.loading ? "spin" : undefined} />
        </button>}
        <input type="checkbox" role="switch" aria-label={switchLabel} checked={checked}
          disabled={actions.busy || !store.data || switchDisabled} onChange={(event) => void onToggle(event.target.checked)} />
        <ChevronDown size={16} className="integration-chevron" aria-hidden="true" />
      </div>
      {actions.job && <p className="integration-note" role="status"><LoaderCircle size={14} className="spin" />{actions.job}</p>}
      {actions.error && <div className="error-message" role="alert">{actions.error}</div>}
      {actions.notice && <p className="integration-note" role="status"><Check size={14} /><span>{actions.notice}</span></p>}
      {/* Kept once opened, so folding a card never drops a draft. */}
      {children && <div className="integration-body" hidden={!open}>{children}</div>}
    </section>
  );
}

export function Advanced({ children, title = "高级设置", ...props }) {
  return <details className="integration-advanced" {...props}><summary>{title}</summary><div>{children}</div></details>;
}

export function Choice({ label, value, options, role = "button", disabled, onChange }) {
  const radio = role === "radio";
  return (
    <div className="integration-field">
      <span className="integration-label">{label}</span>
      <div className="segmented" role={radio ? "radiogroup" : "group"} aria-label={label}>
        {options.map(([id, text, extra]) => (
          <button key={id} type="button" className={value === id ? "selected" : ""} disabled={disabled} {...extra}
            {...(radio ? { role: "radio", "aria-checked": value === id } : { "aria-pressed": value === id })}
            onClick={() => onChange(id)}>{text}</button>
        ))}
      </div>
    </div>
  );
}

export function Toggle({ title, hint, ...props }) {
  return <label className="toggle-row">
    <span><strong>{title}</strong><small>{hint}</small></span>
    <input type="checkbox" role="switch" {...props} />
  </label>;
}

// Which Cage account each Agent uses inside the integration.
export function AccountBindings({ service, name, bindings, active, disabled, onChange, optionLabel, note }) {
  const { bindableAgents, accounts, errors, loading, retry } = service;
  return (
    <div className="integration-bindings">
      <strong>Agent 账号</strong>
      <small>默认由 Super Cage 自动调度，也可以固定到某个账号。</small>
      {Object.keys(errors).length > 0 && <button type="button" disabled={loading} onClick={retry}>重试账号列表</button>}
      {bindableAgents.map(({ spec }) => {
        const value = Object.hasOwn(bindings, spec.id) ? bindings[spec.id] : "auto";
        const own = accounts[spec.id] || [];
        return (
          <div key={spec.id} className="integration-binding">
            <AgentIcon agentId={spec.id} glyph={spec.glyph} accentColor={spec.accent_color} size={18} decorative />
            <span title={active?.[spec.id] ? "当前生效：" + active[spec.id] : undefined}>{spec.name}</span>
            <InlineSelect aria-label={optionLabel(spec.name)} value={value} disabled={disabled} onValueChange={(next) => onChange(spec.id, next)}>
              <option value="auto">自动调度</option>
              <option value="default">客机默认登录</option>
              {!["auto", "default"].includes(value) && !own.some((account) => account.id === value) &&
                <option value={value} disabled>已保存的固定账号（当前不可用）</option>}
              {own.map((account) => <option key={account.id} value={account.id}>
                {account.label || account.email || account.username || account.provider || account.key_hint || account.id}
              </option>)}
            </InlineSelect>
            {note?.(spec.id, value, own)}
            {errors[spec.id] && <small className="field-help" role="status">{errors[spec.id]}</small>}
          </div>
        );
      })}
    </div>
  );
}

// Start, or restart and stop, a service managed in the guest.
export function ServiceButtons({ actions, running, disabled, name, store, onRestarted, onStop, startLabel = "启动服务" }) {
  if (!running) return <ActionButton actions={actions} tag="start" icon={Play} disabled={disabled}
    onClick={() => void actions.run("start", async () => { const result = await store.start(); onRestarted?.(); return result; }, name + " 已启动")}>{startLabel}</ActionButton>;
  return <>
    <ActionButton actions={actions} tag="restart" icon={RotateCw} disabled={disabled}
      onClick={() => void actions.run("restart", async () => { const result = await store.restart(); onRestarted?.(); return result; }, name + " 已重启")}>重启</ActionButton>
    <ActionButton actions={actions} tag="stop" icon={Square} disabled={disabled}
      onClick={onStop || (() => void actions.run("stop", () => store.stop(), name + " 已停止"))}>停止</ActionButton>
  </>;
}
