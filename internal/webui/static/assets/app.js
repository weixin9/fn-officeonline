const state = {
  me: null,
  status: null,
  preview: null,
};

const $ = (id) => document.getElementById(id);

function apiBase() {
  const path = location.pathname;
  const marker = "/app/officeonline";
  const idx = path.indexOf(marker);
  if (idx >= 0) return path.slice(0, idx + marker.length);
  return "";
}

async function api(path, options) {
  const res = await fetch(apiBase() + path, {
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    ...options,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new Error(data.error || "请求失败");
  }
  return data;
}

function show(id) {
  ["home-view", "preview-view", "error-view"].forEach((key) => {
    $(key).classList.toggle("hidden", key !== id);
  });
}

function currentFilePath() {
  return new URLSearchParams(location.search).get("path") || "";
}

function openPrivacyModal(viewOnly) {
  $("privacy-modal").classList.remove("hidden");
  $("privacy-accept-row").classList.toggle("hidden", viewOnly);
  $("privacy-close-row").classList.toggle("hidden", !viewOnly);
}

function setupPrivacy() {
  const accepted = localStorage.getItem("officeonline.privacyAccepted.v4") === "1";
  if (!accepted) openPrivacyModal(false);
  $("privacy-check").addEventListener("change", (e) => {
    $("privacy-accept").disabled = !e.target.checked;
  });
  $("privacy-accept").addEventListener("click", () => {
    localStorage.setItem("officeonline.privacyAccepted.v4", "1");
    $("privacy-modal").classList.add("hidden");
  });
  $("privacy-close").addEventListener("click", () => {
    $("privacy-modal").classList.add("hidden");
  });
  $("btn-privacy-full").addEventListener("click", () => openPrivacyModal(true));
}

function formatTime(ts) {
  if (!ts) return "";
  const d = new Date(ts * 1000);
  const pad = (n) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

async function loadHistory() {
  const data = await api("/api/history");
  const items = data.items || [];
  const list = $("history-list");
  list.innerHTML = "";
  $("history-empty").classList.toggle("hidden", items.length > 0);
  $("btn-clear-history").classList.toggle("hidden", items.length === 0);
  items.forEach((item) => {
    const li = document.createElement("li");
    const btn = document.createElement("button");
    btn.type = "button";
    btn.innerHTML = `<strong></strong><span></span>`;
    btn.querySelector("strong").textContent = item.name || item.path;
    btn.querySelector("span").textContent = `${item.displayPath || item.path} · ${formatTime(item.viewedAt)}`;
    btn.addEventListener("click", () => openPreview(item.path));
    li.appendChild(btn);
    list.appendChild(li);
  });
}

async function loadIdentity() {
  state.me = await api("/api/me");
  state.status = await api("/api/status");
  $("subtitle").textContent = state.me.username ? `当前用户 ${state.me.username}` : "飞牛文档预览";
  renderStatus();
  await loadHistory();
  if (state.me.isAdmin) {
    $("settings-panel").classList.remove("hidden");
    const settings = await api("/api/settings");
    $("set-mode").value = settings.mode || "direct";
    $("set-public").value = settings.publicBaseUrl || "";
    $("set-port").value = settings.downloadPort || 18081;
    $("set-listen-ipv6").checked = !!settings.listenIPv6;
    $("set-relay-url").value = settings.relayUrl || "https://msoffice.hwxbox.cn";
    $("set-relay-token").value = settings.relayToken || "";
  }
}

function renderStatus() {
  const s = state.status || {};
  if (s.mode === "relay") {
    $("status-mode").textContent = "中继模式";
    $("status-detail").textContent = s.relayOnline
      ? `已连接 ${s.relayUrl}`
      : `中继未连通${s.relayError ? "：" + s.relayError : ""}`;
  } else {
    $("status-mode").textContent = "公网端口模式";
    $("status-detail").textContent = s.publicBaseUrl
      ? `微软将通过 ${s.publicBaseUrl} 获取文档`
      : "尚未配置 NAS 公网访问地址";
  }
}

async function openPreview(filePath) {
  try {
    const data = await api("/api/preview", {
      method: "POST",
      body: JSON.stringify({ path: filePath }),
    });
    state.preview = data;
    $("file-name").textContent = data.name;
    $("file-path").textContent = data.displayPath || filePath;
    $("office-frame").src = data.embedUrl;
    $("btn-open-office").classList.remove("hidden");
    if (data.warning) {
      $("preview-warning").textContent = data.warning;
      $("preview-warning").classList.remove("hidden");
    } else {
      $("preview-warning").classList.add("hidden");
    }
    show("preview-view");
  } catch (err) {
    $("error-text").textContent = err.message;
    $("btn-open-office").classList.add("hidden");
    show("error-view");
  }
}

function bindEvents() {
  $("btn-home").addEventListener("click", async () => {
    $("btn-open-office").classList.add("hidden");
    $("office-frame").src = "about:blank";
    show("home-view");
    try { await loadHistory(); } catch (_) {}
  });
  $("btn-back-home").addEventListener("click", () => show("home-view"));
  $("btn-open-office").addEventListener("click", () => {
    if (state.preview && state.preview.viewUrl) {
      window.open(state.preview.viewUrl, "_blank", "noopener");
    }
  });
  $("btn-preview-path").addEventListener("click", () => {
    const value = $("manual-path").value.trim();
    if (value) openPreview(value);
  });
  $("btn-clear-history").addEventListener("click", async () => {
    try {
      await api("/api/history", { method: "DELETE" });
      await loadHistory();
    } catch (err) {
      alert(err.message);
    }
  });
  $("btn-reset-token").addEventListener("click", () => {
    $("set-relay-token").value = "11a462afb2281b4e9b77c3fe700876efe94066d0fc407f3a";
  });
  $("btn-save").addEventListener("click", async () => {
    try {
      const saved = await api("/api/settings", {
        method: "POST",
        body: JSON.stringify({
          mode: $("set-mode").value,
          publicBaseUrl: $("set-public").value.trim(),
          downloadPort: Number($("set-port").value || 18081),
          listenIPv6: $("set-listen-ipv6").checked,
          relayUrl: $("set-relay-url").value.trim(),
          relayToken: $("set-relay-token").value.trim(),
        }),
      });
      if (saved.settings && saved.settings.relayToken) {
        $("set-relay-token").value = saved.settings.relayToken;
      }
      if (saved.settings) {
        $("set-listen-ipv6").checked = !!saved.settings.listenIPv6;
      }
      state.status = await api("/api/status");
      renderStatus();
      alert(saved.restartRequired ? "设置已保存。IPv6 监听变更需重启应用后生效。" : "设置已保存");
    } catch (err) {
      alert(err.message);
    }
  });
  $("btn-diagnose").addEventListener("click", async () => {
    try {
      const data = await api("/api/diagnose");
      $("diagnose-result").textContent = JSON.stringify(data, null, 2);
      $("diagnose-result").classList.remove("hidden");
    } catch (err) {
      alert(err.message);
    }
  });
}

async function boot() {
  setupPrivacy();
  bindEvents();
  try {
    await loadIdentity();
    const filePath = currentFilePath();
    if (filePath) {
      $("manual-path").value = filePath;
      await openPreview(filePath);
    }
  } catch (err) {
    $("error-text").textContent = err.message;
    show("error-view");
  }
}

boot();
