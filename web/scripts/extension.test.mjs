import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import vm from "node:vm";

const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");
const bgSrc = fs.readFileSync(path.join(repoRoot, "extension/background.js"), "utf8");
const popupSrc = fs.readFileSync(path.join(repoRoot, "extension/popup.js"), "utf8");

// Mirrors validHeaderName + validateExternalHeaders in traffic/external.go & traffic/replay.go.
const VALID_HEADER_NAME = /^[!#$%&'*+\-.^_`|~0-9a-zA-Z]+$/;
function assertValidExternalHeaders(headers) {
  for (const [k, v] of Object.entries(headers)) {
    assert.match(k, VALID_HEADER_NAME, `invalid header name: ${k}`);
    assert.equal(typeof v, "string", `header value for ${k} must be string`);
    assert.equal(
      v.includes("\r") || v.includes("\n") || v.includes("\u0000"),
      false,
      `header ${k} contains forbidden control chars`,
    );
  }
}

function loadBackground({
  localStorage = { serverUrl: "http://localhost:8787", token: "tok" },
  sessionStorage = {},
  targets = [],
  activeTabId = 42,
  sendCommandImpl,
  fetchImpl,
} = {}) {
  const listeners = { onEvent: null, onDetach: null, onMessage: null };
  const detached = [];
  const badges = [];
  const fetchCalls = [];
  const sessionStore = { ...sessionStorage };
  const localStore = { ...localStorage };

  const chrome = {
    storage: {
      local: {
        get: async (keys) => {
          const out = {};
          for (const k of keys) if (k in localStore) out[k] = localStore[k];
          return out;
        },
      },
      session: {
        get: async (keys) => {
          const out = {};
          for (const k of keys) if (k in sessionStore) out[k] = sessionStore[k];
          return out;
        },
        set: async (obj) => {
          Object.assign(sessionStore, obj);
        },
      },
    },
    tabs: {
      query: async () => (activeTabId == null ? [] : [{ id: activeTabId }]),
    },
    action: {
      setBadgeText: (v) => badges.push(v.text),
      setBadgeBackgroundColor: () => {
        // noop
      },
    },
    debugger: {
      attach: async () => {
        // noop
      },
      detach: async (target) => {
        detached.push(target.tabId);
      },
      getTargets: async () => targets,
      sendCommand: async (target, method, params) => {
        if (sendCommandImpl) return sendCommandImpl(target, method, params);
        if (method === "Network.getResponseBody") return { body: "resp-body", base64Encoded: false };
        return {};
      },
      onEvent: {
        addListener: (fn) => {
          listeners.onEvent = fn;
        },
      },
      onDetach: {
        addListener: (fn) => {
          listeners.onDetach = fn;
        },
      },
    },
    runtime: {
      onMessage: {
        addListener: (fn) => {
          listeners.onMessage = fn;
        },
      },
    },
  };

  const fetchFn = async (url, init) => {
    const parsed = JSON.parse(init.body);
    fetchCalls.push({ url, init, body: parsed });
    if (fetchImpl) return fetchImpl(url, init, parsed);
    return {
      ok: true,
      status: 200,
      json: async () => ({ ingested: parsed.exchanges.length, failed: 0 }),
      text: async () => "ok",
    };
  };

  const ctx = { chrome, fetch: fetchFn, console, URL, Map, Set, Promise };
  vm.runInNewContext(bgSrc, ctx);

  function sendMessage(msg) {
    return new Promise((resolve) => {
      listeners.onMessage(msg, {}, resolve);
    });
  }

  return { listeners, sendMessage, detached, badges, fetchCalls, sessionStore };
}

async function flushMicrotasks() {
  for (let i = 0; i < 12; i++) await Promise.resolve();
}

test("normalizes CDP headers (drops pseudo-headers, sanitizes CR/LF/NUL) and truncates reqBody unconditionally", async () => {
  const bg = loadBackground();
  const startRes = await bg.sendMessage({ type: "start" });
  assert.equal(startRes.ok, true);

  const hugeBody = "A".repeat(300 * 1024);
  bg.listeners.onEvent({ tabId: 42 }, "Network.requestWillBeSent", {
    requestId: "r1",
    request: {
      method: "POST",
      url: "https://target.example/api",
      headers: {
        ":method": "POST",
        ":authority": "target.example",
        "X-Num": 123,
        "X-Bad": "a\r\nb\x00c",
      },
      postData: hugeBody,
    },
  });
  bg.listeners.onEvent({ tabId: 42 }, "Network.responseReceived", {
    requestId: "r1",
    response: {
      status: 200,
      headers: {
        ":status": "200",
        "Content-Type": "image/png",
        "Set-Cookie": "a=1; Path=/\nb=2; HttpOnly\x00",
      },
    },
  });
  bg.listeners.onEvent({ tabId: 42 }, "Network.loadingFinished", { requestId: "r1" });
  await flushMicrotasks();

  await bg.sendMessage({ type: "flushNow" });
  assert.equal(bg.fetchCalls.length, 1);
  const ex = bg.fetchCalls[0].body.exchanges[0];
  assertValidExternalHeaders(ex.requestHeaders);
  assertValidExternalHeaders(ex.responseHeaders);
  assert.equal(":method" in ex.requestHeaders, false);
  assert.equal(":status" in ex.responseHeaders, false);
  assert.equal(ex.requestHeaders["x-num"], "123");
  assert.equal(ex.requestHeaders["x-bad"], "a, bc");
  assert.equal(ex.responseHeaders["set-cookie"], "a=1; Path=/, b=2; HttpOnly");
  // Even though content-type is image/png (skipped response body), requestBody MUST be truncated.
  assert.ok(ex.requestBody.includes("[truncated by extension]"));
  assert.ok(ex.requestBody.length < hugeBody.length);
});

test("rehydrates MV3 service worker state from chrome.storage.session and drains >10 items on stop", async () => {
  const bg = loadBackground({
    sessionStorage: { capturing: true, tabId: 77, ingested: 3, failed: 0, lastError: "" },
    targets: [{ tabId: 77, attached: true }],
  });

  // Fire 14 exchanges without calling start() in this fresh worker instance.
  for (let i = 0; i < 14; i++) {
    bg.listeners.onEvent({ tabId: 77 }, "Network.requestWillBeSent", {
      requestId: `req-${i}`,
      request: { method: "GET", url: `https://example.com/${i}`, headers: {} },
    });
    bg.listeners.onEvent({ tabId: 77 }, "Network.responseReceived", {
      requestId: `req-${i}`,
      response: { status: 200, headers: { "content-type": "text/plain" } },
    });
    bg.listeners.onEvent({ tabId: 77 }, "Network.loadingFinished", { requestId: `req-${i}` });
  }
  // Also fire a loadingFailed to verify cleanup doesn't throw or queue.
  bg.listeners.onEvent({ tabId: 77 }, "Network.requestWillBeSent", {
    requestId: "req-fail",
    request: { method: "GET", url: "https://example.com/fail", headers: {} },
  });
  bg.listeners.onEvent({ tabId: 77 }, "Network.loadingFailed", { requestId: "req-fail" });

  await flushMicrotasks();
  await bg.sendMessage({ type: "stop" });

  const totalSent = bg.fetchCalls.reduce((n, c) => n + c.body.exchanges.length, 0);
  assert.equal(totalSent, 14);
  const state = await bg.sendMessage({ type: "getState" });
  assert.equal(state.capturing, false);
  assert.equal(state.queued, 0);
  assert.equal(state.ingested, 17);
});

test("rolls back debugger.detach when Network.enable fails and records lastError", async () => {
  const bg = loadBackground({
    sendCommandImpl: async (_target, method) => {
      if (method === "Network.enable") throw new Error("cannot enable");
      return {};
    },
  });
  const res = await bg.sendMessage({ type: "start" });
  assert.equal(res.ok, false);
  assert.match(res.error, /Network\.enable failed: cannot enable/);
  assert.deepEqual(bg.detached, [42]);
  const st = await bg.sendMessage({ type: "getState" });
  assert.equal(st.capturing, false);
  assert.match(st.lastError, /Network\.enable failed/);
});

test("popup preserves start error across refreshState and warns on non-localhost http://", async () => {
  const elements = new Map();
  const makeEl = () => {
    const handlers = {};
    return {
      value: "",
      textContent: "",
      addEventListener(ev, fn) {
        handlers[ev] = fn;
      },
      trigger(ev) {
        return handlers[ev]?.();
      },
    };
  };
  for (const id of ["serverUrl", "token", "warning", "save", "start", "stop", "flush", "status", "error"]) {
    elements.set(id, makeEl());
  }

  let getStateResponse = { capturing: false, tabId: null, ingested: 0, failed: 0, queued: 0, lastError: "" };
  const chrome = {
    storage: {
      local: {
        get: async () => ({ serverUrl: "http://192.168.1.50:8787", token: "tok" }),
        set: async () => {
          // noop
        },
      },
    },
    runtime: {
      sendMessage: async (msg) => {
        if (msg.type === "start") return { ok: false, error: "attach failed: DevTools open" };
        if (msg.type === "getState") return getStateResponse;
        return { ok: true };
      },
    },
  };

  vm.runInNewContext(popupSrc, {
    chrome,
    document: { getElementById: (id) => elements.get(id) },
    URL,
    setTimeout: () => 1,
    setInterval: () => 1,
  });
  await flushMicrotasks();

  // Non-localhost http:// triggers warning.
  assert.match(elements.get("warning").textContent, /unencrypted/);

  // Localhost http:// clears warning.
  elements.get("serverUrl").value = "http://localhost:8787";
  elements.get("serverUrl").trigger("input");
  assert.equal(elements.get("warning").textContent, "");

  // Failed start error is NOT cleared by immediate refreshState even if getState has empty lastError.
  await elements.get("start").trigger("click");
  await flushMicrotasks();
  assert.equal(elements.get("error").textContent, "attach failed: DevTools open");

  // Null getState response does not throw.
  getStateResponse = null;
  await elements.get("flush").trigger("click");
  await flushMicrotasks();
  assert.equal(elements.get("status").textContent, "○ Unavailable");
});
