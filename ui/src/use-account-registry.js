import { useCallback, useEffect, useRef, useState } from "react";
import { api } from "./api";

const names = { claude: "Claude", codex: "Codex" };

// The registered Claude or Codex accounts. Ordinary reads never start an
// upstream usage query. enabled is false where Codex is absent
// (codexSurfaces): nothing is read then.
export function useAccountRegistry(provider, enabled = true) {
  const [registry, setRegistry] = useState(null);
  const [error, setError] = useState("");
  const generation = useRef(0);
  const pendingMutation = useRef(0);
  const polling = useRef(false);
  const load = useCallback(async (change, visiblePanel = false) => {
    if (!change && (pendingMutation.current || (visiblePanel && polling.current))) return;
    const request = ++generation.current;
    if (change) pendingMutation.current++;
    else if (visiblePanel) polling.current = true;
    try {
      const value = await api(`/${provider}-accounts${visiblePanel ? "?panel=visible" : ""}`, change);
      if (!Array.isArray(value?.accounts)) throw new Error(`无法读取 ${names[provider]} 账号列表`);
      if (generation.current === request) {
        setRegistry(value);
        setError("");
      }
      return value.accounts;
    } catch (e) {
      if (generation.current === request) setError(e.message);
      if (change) throw e;
    } finally {
      if (change) pendingMutation.current--;
      else if (visiblePanel) polling.current = false;
    }
  }, [provider]);
  useEffect(() => {
    if (!enabled) return;
    load();
    return () => { generation.current++; };
  }, [load, enabled]);
  return { accounts: registry?.accounts ?? null, detected: registry?.detected,
    detectionStatus: registry?.detection_status, detectionError: registry?.detection_error,
    usageRunning: registry?.usage_panel_running, usageUnavailable: registry?.usage_unavailable_reason,
    guestSupported: registry?.guest_supported !== false, loginPending: Boolean(registry?.login_pending),
    scheduling: registry?.scheduling || {mode:"balanced",switch_policy:"ask"}, schedulingAPI: registry?.scheduling_api || 0,
    handoff_api: registry?.handoff_api || 0, loginNotice: registry?.login_notice, error, load };
}
