import { isRemoteClient } from "./client-context.mjs";

// T3 Code, Magpie, Herdr and Orca answer these questions the same way.
const says = (store, key, value) => store?.[key] === value || store?.data?.[key] === value;

export const managedSupported = (store, status = null) => !says(store, "supports_managed", false) &&
  (!["windows-11", "windows-remote"].includes(status?.guest_system) || says(store, "supports_managed", true));

const isDesktopWebView = () => typeof window !== "undefined" &&
  Boolean(window.webkit?.messageHandlers?.cage || window.chrome?.webview);

export const directAvailable = (store) =>
  !says(store, "direct_available", false) && !isDesktopWebView() && !isRemoteClient();

function urlOrigin(value) {
  try {
    const { protocol, origin } = new URL(value);
    return protocol === "http:" || protocol === "https:" ? origin.toLowerCase() : "";
  } catch {
    return "";
  }
}

function serves(store, tab, port) {
  if (!store?.enabled || ["terminal", "editor", "browser-settings"].includes(tab.kind)) return false;
  const origin = urlOrigin(tab.url);
  if (!origin) return false;
  return origin === urlOrigin(store.url) || (store.mode === "external"
    ? origin === urlOrigin(store.external_url)
    : port > 0 && [`http://127.0.0.1:${port}`, `http://localhost:${port}`].includes(origin));
}

// Whether a browser tab shows the configured T3 Code or Magpie page.
export const isT3CodeTab = (tab, t3code) =>
  Boolean(tab) && (tab.kind === "t3code" || serves(t3code, tab, Number(t3code?.port)));
export const isMagpieTab = (tab, magpie) => Boolean(tab && magpie?.enabled) &&
  (tab.kind === "magpie" || (tab.kind !== "t3code" && serves(magpie, tab, Number(magpie.port) || 3430)));

export const versionLabel = (version) => "v" + version.replace(/^v/i, "");
