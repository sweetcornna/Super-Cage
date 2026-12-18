import { rankOf } from "./session-order.mjs";
import { reuseItems } from "./poll-state.mjs";

// Browser events carry only browser tabs. Full polls also retire closed
// terminals, except for placeholders still being created on this client.
export function reconcileTabs(previous, incoming, browserOnly = false) {
  const remaining = new Map(incoming.map(tab => [tab.id, tab]));
  const next = [];
  for (const tab of previous) {
    if (remaining.has(tab.id)) {
      next.push(remaining.get(tab.id));
      remaining.delete(tab.id);
    } else if (tab.pending || (browserOnly && tab.kind === "terminal")) next.push(tab);
  }
  return reuseItems(previous, next.concat([...remaining.values()]));
}

export function readLocal(key, fallback) {
  try {
    return JSON.parse(localStorage.getItem(key)) ?? fallback;
  } catch {
    return fallback;
  }
}

export function orderedTabs(tabs, saved) {
  const index = rankOf(saved.order || []);
  return [...tabs].sort((a, b) => {
    const pinned =
      Number(Boolean(saved[b.id]?.pinned)) -
      Number(Boolean(saved[a.id]?.pinned));
    return pinned || index(a.id) - index(b.id);
  });
}

const clientMount = /^\/run\/cage-client-projects\/[0-9a-f]{32}$/;
const folderName = (path) => path?.split(/[\\/]/).filter(Boolean).at(-1);

export function rememberClientProjectName(share) {
  if (!clientMount.test(share.guest_path)) return;
  try { sessionStorage.setItem(share.guest_path, folderName(share.path)); }
  catch { /* The mount is usable without browser storage. */ }
}

export function projectGroups(status) {
  return status?.project_groups || (status?.projects || []).map(path => ({ workspace: path, name: projectName(path), folders: [path] }));
}

export function projectName(path, groups = []) {
  if (clientMount.test(path)) {
    try { return sessionStorage.getItem(path) || "本机共享项目"; }
    catch { return "本机共享项目"; }
  }
  const group = groups.find(item => item.workspace === path || item.folders.includes(path));
  if (group?.name) return group.name;
  return folderName(path) || "新项目";
}

export function tabName(tab, saved, project) {
  return (tab.incognito ? "无痕 · " : "") + (
    saved[tab.id]?.title ||
    (tab.kind === "editor"
      ? `文件 · ${tab.workspace ? projectName(tab.workspace) : project}`
      : tab.title) ||
    "新标签页"
  );
}

// The focused tab and its neighbour retain their screen positions on focus changes.
export function focusTab(layout, id) {
  if (layout.active === id) return layout;
  if (!id) return { active: "" };
  if (layout.other === id)
    return { active: id, other: layout.active, side: layout.side === "left" ? "right" : "left" };
  if (layout.other && id.startsWith("terminal:") !== layout.active.startsWith("terminal:") &&
      id.startsWith("terminal:") === layout.other.startsWith("terminal:"))
    return { ...focusTab(layout, layout.other), active: id };
  return { ...layout, active: id };
}

export function splitTab(layout, tabs, id, side) {
  const ids = new Set(tabs.map(tab => tab.id));
  if (!ids.has(id)) return layout;
  const opposite = layout.side === side ? layout.other : layout.active;
  const other = [opposite, layout.other, layout.active, ...ids]
    .find(candidate => candidate !== id && ids.has(candidate));
  return other ? { active: id, other, side } : layout;
}
