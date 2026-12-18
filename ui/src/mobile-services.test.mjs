import assert from "node:assert/strict";
import test from "node:test";

globalThis.location = { pathname: "/" };
globalThis.sessionStorage = { getItem: () => null };

const { files } = await import("./mobile-cli/services.mjs");

test("aborting a queued upload rejects immediately without leaking slots", async () => {
  const originalFetch = globalThis.fetch;
  const starts = [];
  let seq = 0;
  globalThis.fetch = (url) => {
    if (String(url).endsWith("/files/upload/start")) {
      return new Promise((resolve) => {
        const id = `up-${++seq}`;
        starts.push(() =>
          resolve(
            new Response(JSON.stringify({ id }), {
              status: 200,
              headers: { "Content-Type": "application/json" },
            }),
          ),
        );
      });
    }
    return Promise.resolve(
      new Response(JSON.stringify({ ok: true }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }),
    );
  };

  try {
    const file = new File(["hello"], "note.txt", { type: "text/plain" });
    const active = Array.from({ length: 4 }, (_, i) =>
      files.upload("proj", ".", file, { name: `f${i}.txt` }),
    );
    while (starts.length < 4) await new Promise((r) => setTimeout(r, 5));

    const queuedController = new AbortController();
    const queued = files.upload("proj", ".", file, {
      name: "queued.txt",
      signal: queuedController.signal,
    });
    const reason = new DOMException("cancelled while queued", "AbortError");
    queuedController.abort(reason);
    await assert.rejects(queued, (err) => err === reason);

    // Pre-aborted upload also rejects immediately without entering the queue.
    const preAborted = new AbortController();
    preAborted.abort(reason);
    await assert.rejects(
      files.upload("proj", ".", file, { name: "pre.txt", signal: preAborted.signal }),
      (err) => err === reason,
    );

    // Release the 4 active uploads and confirm a new upload still acquires a slot cleanly.
    while (starts.length) starts.shift()();
    await Promise.all(active);

    const followUp = files.upload("proj", ".", file, { name: "after.txt" });
    while (starts.length < 1) await new Promise((r) => setTimeout(r, 5));
    starts.shift()();
    await followUp;
  } finally {
    globalThis.fetch = originalFetch;
  }
});
