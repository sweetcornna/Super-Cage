import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, uploadFile } from "./api";
import { agentPackagePath, integrationJob } from "./agent-accounts-state.mjs";

// Read once even when a job ends and the environment becomes ready in the same poll.
function useIntegrationRefresh(name, refresh, generation, vmRunning, ready, job) {
  const previous = useRef(null);
  const finished = integrationJob(name, job);
  useEffect(() => {
    const last = previous.current;
    const force = Boolean(finished && finished !== last?.finished);
    if (force || !last || last.vmRunning !== vmRunning || last.ready !== ready) void refresh(force);
    previous.current = { finished, vmRunning, ready };
  }, [refresh, vmRunning, ready, finished]);
  useEffect(() => () => { generation.current++; previous.current = null; }, [generation]);
}

// Manages the universal Agent CLI catalog, guest installation state,
// prerequisites, and per-agent terminal configuration without background polling.
export function useAgents({ vmRunning = false, ready = false, job = null } = {}) {
  const [data, setData] = useState(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const generation = useRef(0);

  const refresh = useCallback(async (force = false) => {
    const request = ++generation.current;
    setLoading(true);
    try {
      const result = await api(force ? "/agent-clis?force=1&refresh=1" : "/agent-clis");
      if (generation.current === request) {
        setData(result);
        setError("");
      }
      return result;
    } catch (e) {
      if (generation.current === request) setError(e.message);
      return null;
    } finally {
      if (generation.current === request) setLoading(false);
    }
  }, []);

  useIntegrationRefresh("agent", refresh, generation, vmRunning, ready, job);

  // restore: install from the official channel and drop a pinned local package.
  const install = useCallback(async (agentId, channel, { restore = false } = {}) => {
    return await api("/agent-clis/install", { agent_id: agentId, channel, ...(restore ? { restore: true } : {}) });
  }, []);

  const installPackage = useCallback(async (agentId, file, { onProgress } = {}) => {
    return await uploadFile(agentPackagePath(agentId, file.name), file, { onProgress });
  }, []);

  const uninstall = useCallback(async (agentId, channel = "") => {
    return await api("/agent-clis/uninstall", { agent_id: agentId, channel });
  }, []);

  const saveConfig = useCallback(async (patch) => {
    const result = await api("/agent-clis/config", patch);
    if (result?.agents) {
      generation.current++;
      setLoading(false);
      setData(result);
      setError("");
    }
    return result;
  }, []);

  const saveCustom = useCallback(async (spec) => {
    const result = await api("/agent-clis/custom", spec);
    if (result?.agents) {
      generation.current++;
      setLoading(false);
      setData(result);
      setError("");
    }
    return result;
  }, []);

  const deleteCustom = useCallback(async (id) => {
    const result = await api("/agent-clis/custom/" + encodeURIComponent(id), undefined, "DELETE");
    if (result?.agents) {
      generation.current++;
      setLoading(false);
      setData(result);
      setError("");
    }
    return result;
  }, []);

  const agents = data?.agents || [];
  const installedAgents = useMemo(
    () => agents.filter((entry) => entry.spec.id === "claude" || Boolean(entry.runtime?.installed)),
    [agents],
  );
  const byId = useMemo(
    () => new Map(agents.map((entry) => [entry.spec.id, entry])),
    [agents],
  );

  return {
    data,
    agents,
    installedAgents,
    byId,
    prerequisites: data?.prerequisites || {},
    probedAt: data?.probed_at || 0,
    probeError: data?.probe_error || "",
    loading,
    error,
    refresh,
    install,
    installPackage,
    uninstall,
    saveConfig,
    saveCustom,
    deleteCustom,
  };
}

// What the optional integrations share: the server's state, read again when the
// environment changes (never polled while idle), and posts that answer with it.
function useIntegration(name, { vmRunning = false, ready = false, job = null } = {}, probes = true) {
  const [data, setData] = useState(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const generation = useRef(0);

  // An answer newer than a read still under way replaces that read.
  const settle = useCallback((next) => {
    generation.current++;
    setLoading(false);
    setData(next);
    setError("");
  }, []);

  const refresh = useCallback(async (force = false) => {
    const request = ++generation.current;
    setLoading(true);
    try {
      const result = await api("/" + name + (force && probes ? "?force=1" : ""));
      if (generation.current === request) {
        setData(result);
        setError("");
      }
      return result;
    } catch (e) {
      if (generation.current === request) setError(e.message);
      return null;
    } finally {
      if (generation.current === request) setLoading(false);
    }
  }, [name, probes]);

  useIntegrationRefresh(name, refresh, generation, vmRunning, ready, job);

  const post = useCallback((action, body = {}) => api("/" + name + "/" + action, body), [name]);
  const update = useCallback(async (action, body) => {
    const result = await post(action, body);
    if (result && typeof result === "object") settle(result);
    return result;
  }, [post, settle]);
  // Opening answers with an address, not the whole state: merge what it tells.
  const open = useCallback(async (options, merge) => {
    const result = await post("open", options);
    if (result && typeof result === "object") {
      if (data) { generation.current++; setLoading(false); }
      setData((previous) => previous && { ...previous, ...merge(result, previous), error: "" });
      setError("");
    }
    return result;
  }, [data, post]);
  const actions = useMemo(() => ({
    saveConfig: (patch) => update("config", patch),
    start: () => update("start"),
    stop: () => update("stop"),
    restart: () => update("restart"),
  }), [update]);

  return {
    post, update, open,
    store: {
      data, loading, error, refresh, ...actions,
      enabled: Boolean(data?.enabled),
      installed: Boolean(data?.installed),
      version: data?.version || "",
      running: Boolean(data?.running),
      supports_managed: data?.supports_managed,
      serverError: data?.error || "",
    },
  };
}

// T3 Code and Magpie: a web UI, managed in the guest or an external instance.
const webIntegration = ({ store, open }, merge = () => ({})) => ({
  ...store,
  mode: store.data?.mode || "managed",
  external_url: store.data?.external_url || "",
  port: store.data?.port || 0,
  open_mode: store.data?.open_mode || "workbench",
  focus_chrome: store.data?.focus_chrome !== false,
  url: store.data?.url || "",
  direct_available: store.data?.direct_available,
  open: (options = {}) => open(options, (result, previous) => ({
    running: previous.mode === "managed" ? true : previous.running,
    url: result.url || previous.url,
    ...merge(result, previous),
  })),
});

export function useT3Code(environment) {
  const integration = useIntegration("t3code", environment, false);
  const { store, post } = integration;
  return {
    ...webIntegration(integration),
    account_bindings: store.data?.account_bindings || {},
    active_bindings: store.data?.active_bindings || {},
    install: (channel = "npm") => post("install", { channel }),
  };
}

export function useMagpie(environment) {
  const integration = useIntegration("magpie", environment);
  const { store, post } = integration;
  return {
    ...webIntegration(integration, (result, previous) => ({
      gateway_running: typeof result.gateway_running === "boolean" ? result.gateway_running : previous.gateway_running,
      gateway_url: result.gateway_url || previous.gateway_url,
    })),
    gateway_port: store.data?.gateway_port || 3425,
    gateway_url: store.data?.gateway_url || "",
    gateway_running: Boolean(store.data?.gateway_running),
    gateway_only: Boolean(store.data?.gateway_only),
    install: () => post("install"),
    uninstall: () => post("uninstall"),
  };
}

export function useHerdr(environment) {
  const { store, post, update } = useIntegration("herdr", environment);
  return {
    ...store,
    takeover_terminals: store.data?.takeover_terminals !== false,
    binary_path: store.data?.binary_path || "",
    server_running: Boolean(store.data?.server_running),
    terminals_count: Number(store.data?.terminals_count) || 0,
    // update: also replace a working herdr-core with a newer release.
    install: (replace = false) => post("install", { update: Boolean(replace) }),
    // force: end the terminals still running in Herdr (the card asks first).
    uninstall: (force = false) => post("uninstall", { force: Boolean(force) }),
    stop: (force = false) => update("stop", { force: Boolean(force) }),
  };
}

// The Orca Server (stablyai/orca server-only orcad) in the guest.
export function useOrca(environment) {
  const { store, post, update, open } = useIntegration("orca", environment);
  const { data, refresh } = store;
  return {
    ...store,
    guest_port: data?.guest_port || 16768,
    host_tunnel_port: data?.host_tunnel_port || 0,
    bind_mode: data?.bind_mode || "loopback",
    server_name: data?.server_name || "",
    auto_sync_projects: data?.auto_sync_projects !== false,
    terminal_memory_max: data?.terminal_memory_max || "",
    account_bindings: data?.account_bindings || {},
    active_bindings: data?.active_bindings || {},
    tailscale_ip: data?.tailscale_ip || "",
    tunnel_active: Boolean(data?.tunnel_active),
    tunnel_port: data?.tunnel_port || 0,
    paired: Boolean(data?.paired),
    paired_name: data?.paired_name || "",
    local_desktop: data?.local_desktop || { installed: false },
    can_auto_pair: Boolean(data?.can_auto_pair),
    download_url: data?.download_url || "https://orca.so",
    is_macos_guest: Boolean(data?.is_macos_guest),
    install: (version = "match_desktop") => post("install", { version }),
    uninstall: ({ purgeData = false, removePaired = false } = {}) =>
      post("uninstall", { purge_data: Boolean(purgeData), remove_paired: Boolean(removePaired) }),
    resetIdentity: () => update("reset-identity"),
    open: (options = {}) => open(options, (result, previous) => ({
      running: true,
      tunnel_active: result.tunnel_port > 0,
      tunnel_port: result.tunnel_port ?? previous.tunnel_port,
      tunnel_endpoint: result.endpoint || previous.tunnel_endpoint,
      paired: Boolean(result.paired),
      paired_name: result.environment_name || previous.paired_name,
    })),
    pair: (options = {}) => post("pair", options),
    registerCodexAccount: async (accountID) => {
      const result = await post("register_codex_account", { account_id: accountID });
      await refresh();
      return result;
    },
    syncProjects: () => post("sync-projects"),
  };
}
