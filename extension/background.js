// ARTEX Traffic Capture — background service worker.
//
// Captures the network activity of one tab through the chrome.debugger API
// (Network domain) and pushes text request/response pairs to the ARTEX
// ingest endpoint in batches. State lives in chrome.storage.session so the
// popup and the (short-lived) service worker share one view; the queue is
// deliberately in-memory — a browser restart drops unsent entries, which is
// the acceptable failure mode for a manual capture session.

const FLUSH_AT = 10; // entries per batch
const MAX_BODY = 256 * 1024; // matches the server-side ingest cap
const SKIP_MIME = ["image/", "font/", "audio/", "video/", "application/octet-stream"];
// Matches validHeaderName in traffic/replay.go (RFC 9110 tchar token).
const VALID_HEADER_NAME = /^[!#$%&'*+\-.^_`|~0-9a-z]+$/;

let session = {
  capturing: false,
  tabId: null,
  queue: [], // pending ExternalExchange objects
  requests: new Map(), // debugger requestId -> partial request info
  ingested: 0,
  failed: 0,
  lastError: "",
};

let hydrated = false;
let hydratingPromise = null;
let flushInFlight = null;

async function saveState() {
  await chrome.storage.session.set({
    capturing: session.capturing,
    tabId: session.tabId,
    ingested: session.ingested,
    failed: session.failed,
    lastError: session.lastError,
    queued: session.queue.length,
  });
}

async function ensureHydrated() {
  if (hydrated) return;
  if (!hydratingPromise) {
    hydratingPromise = (async () => {
      try {
        const saved = await chrome.storage.session.get([
          "capturing",
          "tabId",
          "ingested",
          "failed",
          "lastError",
        ]);
        if (typeof saved.ingested === "number") session.ingested = saved.ingested;
        if (typeof saved.failed === "number") session.failed = saved.failed;
        if (typeof saved.lastError === "string") session.lastError = saved.lastError;

        let targets = null;
        if (chrome.debugger && typeof chrome.debugger.getTargets === "function") {
          try {
            targets = await chrome.debugger.getTargets();
          } catch (_) {
            targets = null;
          }
        }

        if (saved.capturing && saved.tabId != null) {
          const stillAttached = targets
            ? targets.some((t) => t.tabId === saved.tabId && t.attached)
            : true;
          if (stillAttached) {
            session.capturing = true;
            session.tabId = saved.tabId;
          } else {
            session.capturing = false;
            session.tabId = null;
            chrome.action.setBadgeText({ text: "" });
            await saveState();
          }
        } else if (targets) {
          const attached = targets.find((t) => t.attached && t.tabId != null);
          if (attached) {
            session.capturing = true;
            session.tabId = attached.tabId;
            await saveState();
          }
        }
      } finally {
        hydrated = true;
        hydratingPromise = null;
      }
    })();
  }
  await hydratingPromise;
}

async function getConfig() {
  const { serverUrl = "", token = "" } = await chrome.storage.local.get(["serverUrl", "token"]);
  return { serverUrl: serverUrl.replace(/\/+$/, ""), token };
}

async function getActiveTabId() {
  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  return tab ? tab.id : null;
}

function sanitizeHeaderValue(raw) {
  const str = raw == null ? "" : String(raw);
  return str
    .replace(/\x00/g, "")
    .split(/\r?\n/)
    .map((part) => part.replace(/\r/g, "").trim())
    .filter((part) => part.length > 0)
    .join(", ");
}

function normalizeHeaders(rawHeaders) {
  const out = {};
  if (!rawHeaders) return out;
  const append = (rawName, rawVal) => {
    if (rawName == null) return;
    const name = String(rawName).trim().toLowerCase();
    // Drop HTTP/2 pseudo-headers (:method, :path, :authority, :scheme, :status)
    // and any name that would be rejected by server-side validateExternalHeaders.
    if (!name || name.startsWith(":") || !VALID_HEADER_NAME.test(name)) return;
    const value = sanitizeHeaderValue(rawVal);
    out[name] = Object.prototype.hasOwnProperty.call(out, name)
      ? (value ? (out[name] ? `${out[name]}, ${value}` : value) : out[name])
      : value;
  };
  // CDP may supply headers as a plain object (dict) or an array of {name, value}.
  if (Array.isArray(rawHeaders)) {
    for (const h of rawHeaders) {
      if (h) append(h.name, h.value);
    }
  } else if (typeof rawHeaders === "object") {
    for (const [k, v] of Object.entries(rawHeaders)) {
      append(k, v);
    }
  }
  return out;
}

async function start() {
  await ensureHydrated();
  if (session.capturing) return { ok: true };
  const { serverUrl, token } = await getConfig();
  if (!serverUrl || !token) {
    const err = "Set the ARTEX URL and token first.";
    session.lastError = err;
    await saveState();
    return { ok: false, error: err };
  }
  const tabId = await getActiveTabId();
  if (tabId == null) {
    const err = "No active tab.";
    session.lastError = err;
    await saveState();
    return { ok: false, error: err };
  }
  try {
    await chrome.debugger.attach({ tabId }, "1.3");
  } catch (e) {
    const err = `attach failed: ${e.message}`;
    session.lastError = err;
    await saveState();
    return { ok: false, error: err };
  }
  try {
    await chrome.debugger.sendCommand({ tabId }, "Network.enable", {});
  } catch (e) {
    try {
      await chrome.debugger.detach({ tabId });
    } catch (_) {
      // ignore rollback error
    }
    const err = `Network.enable failed: ${e.message}`;
    session.lastError = err;
    await saveState();
    return { ok: false, error: err };
  }
  session = {
    ...session,
    capturing: true,
    tabId,
    queue: [],
    requests: new Map(),
    ingested: 0,
    failed: 0,
    lastError: "",
  };
  chrome.action.setBadgeText({ text: "REC" });
  chrome.action.setBadgeBackgroundColor({ color: "#c2410c" });
  await saveState();
  return { ok: true };
}

async function stop() {
  await ensureHydrated();
  const wasCapturing = session.capturing;
  const tabId = session.tabId;
  session.capturing = false;
  session.tabId = null;
  session.requests.clear();
  if (wasCapturing && tabId != null) {
    await flushAll();
    try {
      await chrome.debugger.sendCommand({ tabId }, "Network.disable", {});
      await chrome.debugger.detach({ tabId });
    } catch (_) {
      // tab may already be gone; nothing to do
    }
  }
  if (session.queue.length > 0) {
    await flushAll();
  }
  chrome.action.setBadgeText({ text: "" });
  await saveState();
  return { ok: true };
}

function skipBody(mimeType) {
  const mt = (mimeType || "").toLowerCase();
  return SKIP_MIME.some((p) => mt.startsWith(p));
}

function truncate(s) {
  if (s.length <= MAX_BODY) return s;
  return s.slice(0, MAX_BODY) + "\n... [truncated by extension]";
}

async function queueExchange(info, response) {
  const reqHeaders = normalizeHeaders(info.headers);
  const respHeaders = normalizeHeaders(response.headers);
  const mime = respHeaders["content-type"] || "";

  let reqBody = truncate(info.postData || "");
  let respBody = "";
  if (!skipBody(mime) && session.tabId != null) {
    try {
      const body = await chrome.debugger.sendCommand(
        { tabId: session.tabId },
        "Network.getResponseBody",
        { requestId: info.requestId },
      );
      if (body && !body.base64Encoded) {
        respBody = truncate(body.body || "");
      }
    } catch (_) {
      // body already discarded by the browser; capture the pair without response body
    }
  }

  session.queue.push({
    method: info.method,
    url: info.url,
    status: response.status || 0,
    requestHeaders: reqHeaders,
    requestBody: reqBody,
    responseHeaders: respHeaders,
    responseBody: respBody,
  });
  if (session.queue.length >= FLUSH_AT) {
    await flush();
  } else {
    await saveState();
  }
}

async function flushOneBatch() {
  if (session.queue.length === 0) return true;
  const { serverUrl, token } = await getConfig();
  if (!serverUrl || !token) {
    session.lastError = "missing server URL or token";
    await saveState();
    return false;
  }
  const batch = session.queue.splice(0, FLUSH_AT);
  let ok = true;
  try {
    const res = await fetch(`${serverUrl}/api/traffic/ingest`, {
      method: "POST",
      headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json" },
      body: JSON.stringify({ exchanges: batch }),
    });
    if (!res.ok) throw new Error(`HTTP ${res.status}: ${(await res.text()).slice(0, 200)}`);
    const out = await res.json();
    session.ingested += out.ingested || 0;
    session.failed += out.failed || 0;
    session.lastError = out.failed ? `${out.failed} entries rejected by the server` : "";
  } catch (e) {
    // put the batch back (oldest first) but cap the queue so a dead server
    // cannot grow memory unbounded
    session.queue = batch.concat(session.queue).slice(0, 200);
    session.lastError = e.message;
    ok = false;
  }
  await saveState();
  return ok;
}

async function runFlush(drainAll) {
  await ensureHydrated();
  while (flushInFlight) {
    await flushInFlight;
    if (session.queue.length === 0) return;
    if (!drainAll && session.queue.length < FLUSH_AT) return;
  }
  if (session.queue.length === 0) return;
  const p = (async () => {
    while (session.queue.length > 0) {
      const ok = await flushOneBatch();
      if (!ok) break;
      if (!drainAll && session.queue.length < FLUSH_AT) break;
    }
  })();
  flushInFlight = p;
  try {
    await p;
  } finally {
    if (flushInFlight === p) flushInFlight = null;
  }
}

async function flush() {
  return runFlush(false);
}

async function flushAll() {
  return runFlush(true);
}

chrome.debugger.onEvent.addListener((source, method, params) => {
  (async () => {
    await ensureHydrated();
    if (!session.capturing || !source.tabId || source.tabId !== session.tabId) return;
    if (method === "Network.requestWillBeSent") {
      session.requests.set(params.requestId, {
        requestId: params.requestId,
        method: params.request.method,
        url: params.request.url,
        headers: params.request.headers,
        postData: params.request.postData || "",
      });
    } else if (method === "Network.responseReceived") {
      const info = session.requests.get(params.requestId);
      if (info) info.response = params.response;
    } else if (method === "Network.loadingFinished") {
      const info = session.requests.get(params.requestId);
      session.requests.delete(params.requestId);
      if (!info || !info.response) return;
      await queueExchange(info, info.response);
    } else if (method === "Network.loadingFailed") {
      session.requests.delete(params.requestId);
    }
  })().catch((e) => {
    session.lastError = e?.message || String(e);
    saveState().catch(() => {});
  });
});

chrome.debugger.onDetach.addListener((source) => {
  (async () => {
    await ensureHydrated();
    if (session.capturing && source.tabId === session.tabId) {
      // DevTools opened, or the tab navigated somewhere undebaggable: stop
      // cleanly and flush any queued entries instead of silently dropping them.
      session.capturing = false;
      session.tabId = null;
      session.requests.clear();
      chrome.action.setBadgeText({ text: "" });
      await flushAll();
      session.lastError = session.lastError
        ? `debugger detached (DevTools opened?); ${session.lastError}`
        : "debugger detached (DevTools opened?)";
      await saveState();
    }
  })().catch(() => {});
});

chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
  (async () => {
    try {
      await ensureHydrated();
      switch (msg?.type) {
        case "getState": {
          sendResponse({
            capturing: session.capturing,
            tabId: session.tabId,
            ingested: session.ingested,
            failed: session.failed,
            queued: session.queue.length,
            lastError: session.lastError,
            configured: !!(await getConfig()).serverUrl,
          });
          return;
        }
        case "start":
          sendResponse(await start());
          return;
        case "stop":
          sendResponse(await stop());
          return;
        case "flushNow":
          await flushAll();
          sendResponse(await stateSnapshot());
          return;
        default:
          sendResponse({ ok: false, error: "unknown message" });
      }
    } catch (e) {
      sendResponse({ ok: false, error: e?.message || String(e) });
    }
  })();
  return true; // async sendResponse
});

async function stateSnapshot() {
  return {
    capturing: session.capturing,
    tabId: session.tabId,
    ingested: session.ingested,
    failed: session.failed,
    queued: session.queue.length,
    lastError: session.lastError,
  };
}
