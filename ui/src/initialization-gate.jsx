import React, { Suspense, lazy, useEffect, useState } from "react";
import { LoaderCircle } from "lucide-react";
import { api } from "./api";
import { useAccount } from "./account";
import { BrandMark } from "./brand";
import { isCloudWorkbench } from "./client-context.mjs";
import { DiagnosticSettings } from "./diagnostics.jsx";
import { SafetyMessage } from "./safety-message";
import "./initialization.css";

// The setup wizard loads only on a computer that still needs it.
const Initialization = lazy(() => import("./initialization"));

export function InitializationFrame({ children }) {
  return <main className="initialization"><header className="initialization-brand"><BrandMark size={28} /><strong>Super Cage</strong><span>首次设置</span></header>{children}</main>;
}

// Reads whether setup is needed and otherwise shows the workbench.
const reading = <InitializationFrame><section className="initialization-content"><h1>正在读取环境状态</h1><p role="status"><LoaderCircle size={18} className="spin" />正在检查已有配置和安装进度…</p></section></InitializationFrame>;

export function InitializationGate({ children }) {
  const { account } = useAccount();
  const [state, setState] = useState(null);
  const [error, setError] = useState("");
  const [attempt, retry] = useState(0);
  const remote = isCloudWorkbench();
  useEffect(() => {
    if (remote) return;
    let live = true;
    setError("");
    (async () => {
      const next = await api("/environment/initialization");
      if (next.required && !next.tracked && !next.started && !account?.initial_mac_setup) await api("/environment/initialization", { action: "begin" });
      if (live) setState(next);
    })().catch(error => { if (live) setError(error.message); });
    return () => { live = false; };
  }, [remote, attempt, account?.initial_mac_setup]);
  if (remote) return children;
  if (account?.initial_mac_setup) return <Suspense fallback={reading}><Initialization firstMacSetup /></Suspense>;
  if (error) return <InitializationFrame><section className="initialization-content"><h1>继续准备 Super Cage</h1><p role="alert"><SafetyMessage message={error} /></p><button className="primary" onClick={() => retry(value => value + 1)}>重新连接</button><DiagnosticSettings /></section></InitializationFrame>;
  if (!state) return reading;
  if (!state.required) return children;
  return <Suspense fallback={reading}><Initialization initial={state} onComplete={() => setState({ required: false })} /></Suspense>;
}
