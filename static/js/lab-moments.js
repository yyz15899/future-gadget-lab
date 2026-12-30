(() => {
  const API = "http://localhost:8080/api";
  const listEl = document.getElementById("lab-moments-list");
  if (!listEl) return;

  const composer = document.getElementById("lab-moments-composer");
  const toggleBtn = document.getElementById("lab-moments-admin-toggle");
  const tokenInput = document.getElementById("lab-moments-token");
  const contentInput = document.getElementById("lab-moments-input");
  const postBtn = document.getElementById("lab-moments-post-btn");
  const msgEl = document.getElementById("lab-moments-msg");
  const moreBtn = document.getElementById("lab-moments-more");

  tokenInput.value = localStorage.getItem("lab_admin_token") || "";
  let oldestID = null;
  const pageSize = 15;

  const escapeHtml = (s) =>
    String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

  const formatTime = (iso) => {
    const d = new Date(iso);
    if (isNaN(d.getTime())) return iso || "";
    const p = (n) => String(n).padStart(2, "0");
    return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
  };

  const renderMoment = (m) => {
    const hasToken = !!(tokenInput.value.trim() || localStorage.getItem("lab_admin_token"));
    const del = hasToken ? `<button type="button" class="lab-del-mini" data-del-moment="${m.id}">删除</button>` : "";
    return `
      <div class="lab-timeline-item" data-moment-id="${m.id}">
        <div class="lab-timeline-dot"></div>
        <div class="lab-timeline-card">
          <div class="lab-comment-meta">
            <span class="lab-comment-time">LOG #${m.id} · ${formatTime(m.created_at)}</span>
            ${del}
          </div>
          <div class="lab-comment-body">${escapeHtml(m.content).replace(/\n/g, "<br/>")}</div>
        </div>
      </div>
    `;
  };

  async function loadMoments(append = false) {
    try {
      let url = `${API}/moments?limit=${pageSize}`;
      if (append && oldestID) url += `&before_id=${oldestID}`;
      const resp = await fetch(url);
      if (!resp.ok) throw new Error();
      const items = await resp.json();

      if (!append) listEl.innerHTML = "";
      if (!Array.isArray(items) || items.length === 0) {
        if (!append) listEl.innerHTML = `<div class="lab-search-hint">还没有发布过动态，点右上角「🔑 管理员发布」写下第一条吧～</div>`;
        moreBtn.style.display = "none";
        return;
      }
      oldestID = items[items.length - 1].id;
      listEl.insertAdjacentHTML("beforeend", items.map(renderMoment).join(""));
      moreBtn.style.display = items.length >= pageSize ? "inline-flex" : "none";
    } catch (_) {
      if (!append) listEl.innerHTML = `<div class="lab-search-hint">⚠️ 无法连接到 Go 后端（<code>${API}/moments</code>）。</div>`;
    }
  }

  toggleBtn.addEventListener("click", () => {
    const show = composer.style.display === "none";
    composer.style.display = show ? "block" : "none";
  });

  postBtn.addEventListener("click", async () => {
    const token = tokenInput.value.trim();
    const content = contentInput.value.trim();
    if (!token) { msgEl.textContent = "⚠️ 请先填入 X-Admin-Token"; return; }
    if (!content) { msgEl.textContent = "⚠️ 内容不能为空"; return; }
    localStorage.setItem("lab_admin_token", token);
    msgEl.textContent = "发布中...";
    try {
      const resp = await fetch(`${API}/admin/moments`, {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-Admin-Token": token },
        body: JSON.stringify({ content })
      });
      const data = await resp.json();
      if (!resp.ok) { msgEl.textContent = `⚠️ ${data.error || "发布失败"}`; return; }
      contentInput.value = "";
      msgEl.textContent = "✅ 动态已发布！";
      if (listEl.querySelector(".lab-search-hint")) listEl.innerHTML = "";
      listEl.insertAdjacentHTML("afterbegin", renderMoment(data));
    } catch (_) {
      msgEl.textContent = "⚠️ 无法连接后端";
    }
  });

  listEl.addEventListener("click", async (e) => {
    const btn = e.target.closest("[data-del-moment]");
    if (!btn) return;
    const id = btn.getAttribute("data-del-moment");
    const token = tokenInput.value.trim() || localStorage.getItem("lab_admin_token") || "";
    if (!token) { alert("请先展开管理员面板填入 Token"); return; }
    if (!confirm("确认删除这条动态？")) return;
    const resp = await fetch(`${API}/admin/moments?id=${id}`, {
      method: "DELETE",
      headers: { "X-Admin-Token": token }
    });
    if (resp.ok) btn.closest(".lab-timeline-item")?.remove();
    else alert("删除失败，请检查 Token");
  });

  moreBtn.addEventListener("click", () => loadMoments(true));
  loadMoments(false);
})();
