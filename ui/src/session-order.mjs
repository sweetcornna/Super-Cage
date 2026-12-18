// Go emits UTC with variable fractional digits. Compare without the final
// Z so a shorter prefix sorts earlier, retaining sub-millisecond precision.
export function newestFirst(a, b) {
  const x = a.updated_at?.slice(0, -1) || "", y = b.updated_at?.slice(0, -1) || "";
  return x === y ? 0 : x > y ? -1 : 1;
}

export const sessionKey = tab => tab.cli_session_id ? `session:${tab.cli_session_id}` : tab.id;

// Route each row once, retaining its position across a project's folders.
// A shared folder can belong to several projects.
export function projectRows(projects, sessions, tabs = []) {
  const rows = new Map(), byFolder = new Map();
  for (const project of projects) {
    const path = project.workspace ?? project.path;
    const folders = project.folders?.length ? project.folders : [path];
    const row = { project, folders, sessions: [], terminals: [] };
    rows.set(path, row);
    for (const folder of new Set(folders)) {
      if (!byFolder.has(folder)) byFolder.set(folder, []);
      byFolder.get(folder).push(row);
    }
  }
  for (const session of sessions)
    for (const row of byFolder.get(session.workspace) || []) row.sessions.push(session);
  for (const tab of tabs) {
    if (tab.kind !== "terminal") continue;
    for (const row of byFolder.get(tab.workspace) || []) row.terminals.push(tab);
  }
  return rows;
}

export function rankOf(order) {
  const ranks = new Map();
  for (let i = order.length - 1; i >= 0; i--) ranks.set(order[i], i);
  return id => ranks.get(id) ?? order.length;
}

export function projectSessionRows(tabs, sessions, saved, manualOrder, baseline) {
  const byId = new Map(), live = new Map();
  for (const session of sessions) if (!byId.has(session.id)) byId.set(session.id, session);
  for (const tab of tabs) if (!tab.closed && !live.has(tab.cli_session_id)) live.set(tab.cli_session_id, tab);
  const rows = [
    ...sessions.map(session => live.get(session.id) || ({
      id: `session:${session.id}`, kind: "terminal", workspace: session.workspace,
      title: session.title, cli_session_id: session.id, historySession: session,
      claudeAccountNumber: session.claudeAccountNumber,
    })),
    ...tabs.filter(tab => !byId.has(tab.cli_session_id)),
  ].map(tab => {
    const session = byId.get(tab.cli_session_id);
    return { ...tab, claudeAccountNumber: session?.account_id ? session.claudeAccountNumber : tab.claudeAccountNumber,
      sessionActive: Boolean(session?.active),
      sessionRunningElsewhere: Boolean(tab.historySession && session?.running),
      sessionClaudeDesktop: Boolean(tab.historySession && session?.running && session?.claude_desktop),
      sessionPinned: Boolean(session ? session.pinned : saved[tab.id]?.pinned),
      earlierParts: Number(session?.earlier_parts) > 0 ? Number(session.earlier_parts) : 0,
      earlierSession: session && Number(session.earlier_parts) > 0 ? session : undefined };
  });
  for (const row of rows) {
    const key = sessionKey(row);
    if (!baseline.has(key)) baseline.set(key, baseline.size);
  }
  const rank = manualOrder && rankOf(manualOrder);
  return rows.sort((a, b) => {
    const x = sessionKey(a), y = sessionKey(b);
    const priority = rank ? rank(x) - rank(y) :
      Number(b.sessionActive) - Number(a.sessionActive) || Number(b.sessionPinned) - Number(a.sessionPinned);
    return priority || baseline.get(x) - baseline.get(y);
  });
}
