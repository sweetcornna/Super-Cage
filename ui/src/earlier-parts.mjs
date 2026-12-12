import { momentLabel as clearedWhen } from "./local-time.mjs";

// What /clear left behind in a session (清除前的对话): the server keeps each
// earlier conversation as a read-only part of the same entry.
export const earlierCount = (session) => Number(session?.earlier_parts) > 0 ? Math.floor(Number(session.earlier_parts)) : 0;

// The routes, desktop (/api/cli) or phone (/api/mobile/cli).
export function earlierPath(base, id, cli = "", action = "") {
  return base + "/" + encodeURIComponent(id) + "/earlier" + (cli ? "/" + encodeURIComponent(cli) : "") + (action ? "/" + action : "");
}

export { clearedWhen };

export const earlierTitle = (part) => (part?.prompt || "").trim() || "（没有提问）";

export function earlierName(part, now) {
  return "清除于 " + clearedWhen(part.cleared_at, now) + "：" + earlierTitle(part) + (part.turns > 0 ? "，" + part.turns + " 轮" : "");
}
