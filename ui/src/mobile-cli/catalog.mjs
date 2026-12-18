import { keepSame } from "../poll-state.mjs";

export function mergeCatalog(previous, projects, list) {
  const old = new Map(previous?.sessions.map(row => [row.id, row]));
  const sessions = (list.sessions || []).map(row => {
    const current = old.get(row.id);
    // A chat read can finish after the list was requested but before it arrives.
    const latest = current && current.generation === row.generation && current.revision > row.revision ? current : row;
    return list.notice ? { ...latest, active: false } : latest;
  });
  return keepSame(previous, { ...projects, sessions });
}

export function groupBookmarks({ folders, items }) {
  const grouped = new Map(folders.map(folder => [folder.id, []]));
  grouped.set("", []);
  for (const item of items) (grouped.get(item.folder_id) || grouped.get("")).push(item);
  return grouped;
}
