const $ = (id) => document.getElementById(id);

let localError = "";

function isInsecureRemoteHttp(rawUrl) {
  const trimmed = (rawUrl || "").trim();
  if (!trimmed) return false;
  try {
    const u = new URL(trimmed);
    if (u.protocol !== "http:") return false;
    const host = u.hostname.toLowerCase();
    return host !== "localhost" && host !== "127.0.0.1" && host !== "::1" && host !== "[::1]";
  } catch (_) {
    return false;
  }
}

function updateUrlWarning() {
  const el = $("warning");
  if (!el) return;
  const val = $("serverUrl")?.value ?? "";
  el.textContent = isInsecureRemoteHttp(val)
    ? "Warning: non-localhost http:// sends your token and captured traffic unencrypted. Prefer https:// for remote ARTEX instances."
    : "";
}

async function refreshState() {
  try {
    const st = await chrome.runtime.sendMessage({ type: "getState" });
    if (!st || typeof st !== "object") {
      $("status").textContent = "○ Unavailable";
      if (localError) $("error").textContent = localError;
      return;
    }
    const lines = [];
    lines.push(st.capturing ? `● Recording tab ${st.tabId}` : "○ Not recording");
    lines.push(`ingested: ${st.ingested ?? 0} · queued: ${st.queued ?? 0} · failed: ${st.failed ?? 0}`);
    const errMsg = st.capturing ? "" : (st.lastError || localError || "");
    if (st.lastError) lines.push(st.lastError);
    $("status").textContent = lines.join("\n");
    if (st.capturing) localError = "";
    $("error").textContent = errMsg;
  } catch (e) {
    $("error").textContent = e?.message || "Unable to reach extension background worker.";
  }
}

$("serverUrl").addEventListener("input", updateUrlWarning);

$("save").addEventListener("click", async () => {
  const serverUrl = $("serverUrl").value.trim();
  const token = $("token").value.trim();
  await chrome.storage.local.set({ serverUrl, token });
  updateUrlWarning();
  localError = "";
  $("save").textContent = "Saved ✓";
  setTimeout(() => {
    $("save").textContent = "Save settings";
  }, 1200);
});

$("start").addEventListener("click", async () => {
  localError = "";
  try {
    const out = await chrome.runtime.sendMessage({ type: "start" });
    if (out && out.ok === false) {
      localError = out.error || "failed to start";
      $("error").textContent = localError;
    }
  } catch (e) {
    localError = e?.message || "failed to start";
    $("error").textContent = localError;
  }
  await refreshState();
});

$("stop").addEventListener("click", async () => {
  localError = "";
  try {
    await chrome.runtime.sendMessage({ type: "stop" });
  } catch (e) {
    localError = e?.message || "failed to stop";
  }
  await refreshState();
});

$("flush").addEventListener("click", async () => {
  try {
    await chrome.runtime.sendMessage({ type: "flushNow" });
  } catch (e) {
    localError = e?.message || "failed to flush";
  }
  await refreshState();
});

(async () => {
  const { serverUrl = "", token = "" } = await chrome.storage.local.get(["serverUrl", "token"]);
  $("serverUrl").value = serverUrl;
  $("token").value = token;
  updateUrlWarning();
  await refreshState();
  setInterval(refreshState, 1500);
})();
