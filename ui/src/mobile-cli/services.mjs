import { base64ToBytes } from "../base64.mjs";
import { mobileRequest } from "./transport.mjs";

const post = (path, body, options = {}) => mobileRequest(path, { ...options, body });
const terminalPath = (id) => "/terminals/" + encodeURIComponent(id);

export const environment = {
  status: (options) => mobileRequest("/environment", options),
  run: (action) => post("/environment/" + action, {}),
  proxy: (options) => mobileRequest("/environment/proxy", options),
  select: (nodeID) => post("/environment/proxy/select", { node_id: nodeID }),
  auto: (sourceID) => post("/environment/proxy/select", { source_id: sourceID }),
  delay: (nodeID, options) => post("/environment/proxy/delay", { node_id: nodeID }, options),
};

export const terminals = {
  list: (options) => mobileRequest("/terminals", options),
  create: (kind, workspace) => post("/terminals", { kind, workspace }),
  output: (id, after, options) => mobileRequest(terminalPath(id) + "/output?after=" + after, options),
  input: (id, data) => post(terminalPath(id) + "/input", { data }),
  resize: (id, cols, rows) => post(terminalPath(id) + "/resize", { cols, rows }),
  close: (id) => post(terminalPath(id) + "/close", {}),
};

export function bytesToBase64(bytes) {
  let text = "";
  for (let i = 0; i < bytes.length; i += 0x2000) text += String.fromCharCode.apply(null, bytes.subarray(i, i + 0x2000));
  return btoa(text);
}

const uploadChunk = 48 << 10;
// Files and chat attachments share mobileUploadSlots on the host.
let freeUploads = 4;
const waitingUploads = [];
export const maxUpload = 100 << 20;
const maxPreview = 8 << 20;

export const files = {
  list: (project, path, options) => post("/files/list", { project, path }, options),
  mkdir: (project, path) => post("/files/mkdir", { project, path }),
  async read(project, path, { signal, onProgress }) {
    let offset = 0, version = "", size, mime, binary;
    const parts = [];
    do {
      const chunk = await post("/files/read", { project, path, offset, version }, { signal });
      ({ size, mime, version } = chunk);
      const bytes = base64ToBytes(chunk.data || "");
      if (!offset) {
        binary = bytes.subarray(0, 8192).includes(0);
        if (binary && size > maxPreview) return { binary, complete: false };
      }
      if (!bytes.length) break;
      parts.push(bytes); offset += bytes.length;
      onProgress?.(Math.min(offset, size), size);
    } while (offset < size && offset < maxPreview);
    const bytes = new Uint8Array(offset);
    let at = 0;
    for (const part of parts) { bytes.set(part, at); at += part.length; }
    return { binary, mime, bytes, complete: offset >= size };
  },
  async upload(project, dir, file, { name = file.name, overwrite = false, signal, onProgress } = {}) {
    if (file.size > maxUpload) throw new Error("文件超过 100 MB，请在电脑上传。");
    signal?.throwIfAborted();
    if (freeUploads) freeUploads--;
    else await new Promise((resolve, reject) => {
      const onAbort = () => {
        const index = waitingUploads.indexOf(grant);
        if (index !== -1) waitingUploads.splice(index, 1);
        reject(signal.reason);
      };
      const grant = () => {
        signal?.removeEventListener("abort", onAbort);
        resolve();
      };
      signal?.addEventListener("abort", onAbort, { once: true });
      waitingUploads.push(grant);
    });
    let id;
    try {
      signal?.throwIfAborted();
      const data = new Uint8Array(await file.arrayBuffer());
      const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", data));
      const sha256 = [...digest].map((b) => b.toString(16).padStart(2, "0")).join("");
      signal?.throwIfAborted();
      // Once the host reserves a slot, we need its id even on cancellation.
      ({ id } = await post("/files/upload/start", { project, dir, name, size: data.length, overwrite }));
      signal?.throwIfAborted();
      for (let offset = 0; offset < data.length; offset += uploadChunk) {
        await post("/files/upload/chunk", { id, offset, data: bytesToBase64(data.subarray(offset, offset + uploadChunk)) }, { signal });
        onProgress?.(Math.min(offset + uploadChunk, data.length), data.length);
      }
      return await post("/files/upload/finish", { id, sha256 }, { signal });
    } catch (error) {
      if (id) await post("/files/upload/abort", { id }).catch(() => {});
      throw error;
    } finally {
      if (waitingUploads.length) waitingUploads.shift()();
      else freeUploads++;
    }
  },
};

export const attachmentDir = ".super-cage/attachments";

export function formatSize(size) {
  if (!(size >= 0)) return "";
  if (size < 1024) return size + " B";
  const units = ["KB", "MB", "GB"];
  let value = size / 1024, unit = 0;
  while (value >= 1024 && unit < units.length - 1) { value /= 1024; unit++; }
  return (value >= 10 ? Math.round(value) : value.toFixed(1)) + " " + units[unit];
}
