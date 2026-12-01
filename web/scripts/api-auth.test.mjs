import ts from "typescript";

import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import vm from "node:vm";

const web = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const apiCode = ts.transpileModule(fs.readFileSync(path.join(web, "src/lib/api.ts"), "utf8"), {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText;
const authCode = ts.transpileModule(fs.readFileSync(path.join(web, "src/lib/auth.ts"), "utf8"), {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText;

function setupApi({ mock = false, protocol = "https:", responder } = {}) {
  const requests = [];
  const store = new Map([["artex_token", "tok-123"]]);
  const cookies = [];
  const revoked = [];
  const timers = [];
  const windowObj = { location: { href: "/function/tasks", protocol } };
  const documentObj = {
    set cookie(v) {
      cookies.push(v);
    },
    get cookie() {
      return cookies.at(-1) ?? "";
    },
    body: {
      appendChild() {
        // noop
      },
    },
    createElement() {
      return {
        href: "",
        download: "",
        click() {
          // noop
        },
        remove() {
          // noop
        },
      };
    },
  };
  const exports = {};
  vm.runInNewContext(apiCode, {
    exports,
    window: windowObj,
    document: documentObj,
    localStorage: {
      getItem: (k) => store.get(k) ?? null,
      setItem: (k, v) => store.set(k, v),
      removeItem: (k) => store.delete(k),
    },
    URL: {
      createObjectURL: () => "blob:mock-1",
      revokeObjectURL: (u) => revoked.push(u),
    },
    URLSearchParams,
    Blob,
    FormData: class {
      append() {
        // noop
      }
    },
    setTimeout: (fn, ms) => {
      timers.push({ fn, ms });
      return timers.length;
    },
    require(name) {
      if (name === "@/lib/mock/enabled") return { MOCK: mock };
      if (name === "@/lib/mock/handler") return { mockHandle: () => ({ ok: true }) };
      if (name === "@/i18n")
        return {
          t: (key, vars) => key.replace(/\{(\w+)\}/g, (m, k) => (vars && k in vars ? String(vars[k]) : m)),
        };
      throw new Error(`Unexpected import: ${name}`);
    },
    fetch: async (url, init) => {
      requests.push({ url, init });
      if (responder) return responder(url, init);
      return {
        ok: true,
        status: 200,
        headers: { get: () => "" },
        json: async () => ({ ok: true, items: [], has_more: false, enabled_tools: ["bash"] }),
        text: async () => "ok",
        blob: async () => new Blob(["data"]),
        arrayBuffer: async () => new ArrayBuffer(4),
      };
    },
  });
  return { api: exports.api, ApiError: exports.ApiError, requests, store, cookies, windowObj, revoked, timers };
}

test("login and changePassword 401 do not wipe token or redirect, and preserve error message", async () => {
  const s = setupApi({
    responder: async () => ({
      ok: false,
      status: 401,
      json: async () => ({ error: "Current password is wrong" }),
    }),
  });

  await assert.rejects(s.api.login("ARTEX", "bad"), (err) => {
    assert.ok(err instanceof s.ApiError);
    assert.equal(err.status, 401);
    assert.equal(err.message, "Current password is wrong");
    return true;
  });
  assert.equal(s.store.get("artex_token"), "tok-123");
  assert.equal(s.windowObj.location.href, "/function/tasks");

  await assert.rejects(s.api.changePassword("bad", "newpass123456"), (err) => {
    assert.ok(err instanceof s.ApiError);
    assert.equal(err.status, 401);
    assert.equal(err.message, "Current password is wrong");
    return true;
  });
  assert.equal(s.store.get("artex_token"), "tok-123");
  assert.equal(s.windowObj.location.href, "/function/tasks");
});

test("non-auth 401 on http() and authFetch() clears session and redirects to /login", async () => {
  for (const call of [
    (api) => api.logHistory(100, 50),
    (api) => api.report(),
    (api) => api.workspaceDownload("a/b.txt"),
    (api) => api.interceptGetToolConfig(),
  ]) {
    const s = setupApi({
      responder: async () => ({ ok: false, status: 401, json: async () => ({ error: "Unauthorized" }) }),
    });
    await assert.rejects(() => call(s.api), /Unauthorized/);
    assert.equal(s.store.has("artex_token"), false);
    assert.equal(s.windowObj.location.href, "/login");
    assert.match(s.cookies.at(-1), /Secure/);
  }
});

test("exportFindings and downloadFindingTrafficBody honor MOCK and defer revokeObjectURL", async () => {
  const sMock = setupApi({ mock: true });
  await sMock.api.exportFindings({ format: "json", scope: "all" });
  await sMock.api.downloadFindingTrafficBody("1", "b1", "response");
  assert.equal(sMock.requests.length, 0);
  assert.equal(sMock.revoked.length, 0);
  assert.equal(sMock.timers.length, 2);
  assert.equal(sMock.timers[0].ms, 1000);
  sMock.timers[0].fn();
  assert.equal(sMock.revoked.length, 1);
});

test("skill routes safely encode skill names and multi-segment file paths", async () => {
  const s = setupApi();
  await s.api.readSkillFile("my skill#1", "sub dir/file name?.md");
  await s.api.writeSkillFile("my skill#1", "sub dir/file name?.md", "hi");
  await s.api.deleteSkillPath("my skill#1", "sub dir/file name?.md");
  await s.api.skillVisibility("my skill#1");
  assert.equal(s.requests[0].url, "/api/skills/my%20skill%231/files/sub%20dir/file%20name%3F.md");
  assert.equal(s.requests[1].url, "/api/skills/my%20skill%231/files/sub%20dir/file%20name%3F.md");
  assert.equal(s.requests[2].url, "/api/skills/my%20skill%231/files/sub%20dir/file%20name%3F.md");
  assert.equal(s.requests[3].url, "/api/visibility/skill/my%20skill%231");
});

test("auth.setToken and clearToken include Secure cookie attribute only on https:", () => {
  for (const [protocol, expectSecure] of [
    ["https:", true],
    ["http:", false],
  ]) {
    const cookies = [];
    const exports = {};
    vm.runInNewContext(authCode, {
      exports,
      window: { location: { protocol } },
      localStorage: {
        setItem() {
          // noop
        },
        removeItem() {
          // noop
        },
      },
      document: {
        set cookie(v) {
          cookies.push(v);
        },
      },
    });
    exports.auth.setToken("jwt-token");
    exports.auth.clearToken();
    assert.equal(cookies[0].includes("; Secure"), expectSecure);
    assert.equal(cookies[1].includes("; Secure"), expectSecure);
  }
});
