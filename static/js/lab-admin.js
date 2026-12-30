(() => {
  const API = "http://localhost:8080/api/admin";
  if (!document.getElementById("lab-admin-app")) return;

  const tokenEl = document.getElementById("admin-token");
  const statusEl = document.getElementById("admin-status");
  const listEl = document.getElementById("admin-post-list");

  const secEl = document.getElementById("ed-section");
  const slugEl = document.getElementById("ed-slug");
  const titleEl = document.getElementById("ed-title");
  const descEl = document.getElementById("ed-desc");
  const tagsEl = document.getElementById("ed-tags");
  const coverEl = document.getElementById("ed-cover");
  const contentEl = document.getElementById("ed-content");
  const delBtn = document.getElementById("ed-delete-btn");

  tokenEl.value = localStorage.getItem("lab_admin_token") || "";
  let currentPath = "";

  const getToken = () => {
    const t = tokenEl.value.trim();
    if (t) localStorage.setItem("lab_admin_token", t);
    return t;
  };

  const escapeHtml = (s) =>
    String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

  const setStatus = (msg) => { statusEl.textContent = msg; };

  async function loadPosts() {
    const token = getToken();
    if (!token) { setStatus("⚠️ 请先填入 ADMIN_TOKEN"); return; }
    setStatus("正在加载文章列表...");
    try {
      const resp = await fetch(`${API}/posts`, { headers: { "X-Admin-Token": token } });
      const data = await resp.json();
      if (!resp.ok) { setStatus(`⚠️ ${data.error || "加载失败"}`); return; }
      if (!Array.isArray(data) || data.length === 0) {
        listEl.innerHTML = `<div class="lab-search-hint">暂无文章</div>`;
        setStatus("✅ 已连接");
        return;
      }
      listEl.innerHTML = data
        .map(
          (p) => `
          <button type="button" class="lab-admin-post-item" data-path="${escapeHtml(p.path)}">
            <div class="lab-admin-post-title">${escapeHtml(p.title || p.slug)}</div>
            <div class="lab-admin-post-path">${escapeHtml(p.path)}</div>
          </button>`
        )
        .join("");
      setStatus(`✅ 已连接，共 ${data.length} 篇文章`);
    } catch (_) {
      setStatus("⚠️ 连不上 Go 后端，请确认 server 已启动");
    }
  }

  async function openPost(path) {
    const token = getToken();
    setStatus(`正在读取 ${path}...`);
    const resp = await fetch(`${API}/posts?slug=${encodeURIComponent(path)}`, {
      headers: { "X-Admin-Token": token }
    });
    const data = await resp.json();
    if (!resp.ok) { setStatus(`⚠️ ${data.error || "读取失败"}`); return; }
    currentPath = data.path;
    secEl.value = data.section || "tech";
    slugEl.value = data.slug || "";
    titleEl.value = data.title || "";
    descEl.value = data.description || "";
    tagsEl.value = Array.isArray(data.tags) ? data.tags.join(", ") : "";
    coverEl.value = data.cover || "";
    contentEl.value = data.content || "";
    delBtn.style.display = "inline-flex";
    setStatus(`📝 正在编辑：${data.path}`);
  }

  function clearEditor() {
    currentPath = "";
    slugEl.value = "";
    titleEl.value = "";
    descEl.value = "";
    tagsEl.value = "";
    coverEl.value = "";
    contentEl.value = "";
    delBtn.style.display = "none";
    setStatus("✨ 已切换至新建文章模式");
  }

  async function uploadImage(file, insertInline) {
    const token = getToken();
    if (!token) { setStatus("⚠️ 请先填入 ADMIN_TOKEN"); return; }
    if (!file) return;
    setStatus(`📤 正在上传图片 ${file.name}...`);
    const form = new FormData();
    form.append("file", file);
    try {
      const resp = await fetch(`${API}/upload`, {
        method: "POST",
        headers: { "X-Admin-Token": token },
        body: form
      });
      const data = await resp.json();
      if (!resp.ok) { setStatus(`⚠️ ${data.error || "上传失败"}`); return; }
      if (insertInline) {
        contentEl.value += `\n![${file.name}](${data.path})\n`;
        setStatus(`✅ 图片已上传并插入正文：${data.path}`);
      } else {
        coverEl.value = data.path;
        setStatus(`✅ 封面已上传并自动填入：${data.path}`);
      }
    } catch (_) {
      setStatus("⚠️ 上传失败，请检查后端连接");
    }
  }

  document.getElementById("admin-load-btn").addEventListener("click", loadPosts);
  document.getElementById("admin-new-btn").addEventListener("click", clearEditor);

  document.getElementById("admin-reindex-btn").addEventListener("click", async () => {
    const token = getToken();
    if (!token) { setStatus("⚠️ 请先填入 ADMIN_TOKEN"); return; }
    setStatus("🔄 正在触发 Milvus 全量重建索引...");
    const resp = await fetch(`${API}/reindex?force=true`, {
      method: "POST",
      headers: { "X-Admin-Token": token }
    });
    const data = await resp.json();
    if (!resp.ok) setStatus(`⚠️ ${data.error || "重建失败"}`);
    else setStatus(`✅ 索引重建完成：indexed=${data.indexed}, skipped=${data.skipped}`);
  });

  listEl.addEventListener("click", (e) => {
    const item = e.target.closest("[data-path]");
    if (item) openPost(item.getAttribute("data-path"));
  });

  document.getElementById("ed-upload-cover").addEventListener("change", (e) => {
    uploadImage(e.target.files[0], false);
    e.target.value = "";
  });

  document.getElementById("ed-upload-inline").addEventListener("change", (e) => {
    uploadImage(e.target.files[0], true);
    e.target.value = "";
  });

  document.getElementById("ed-save-btn").addEventListener("click", async () => {
    const token = getToken();
    if (!token) { setStatus("⚠️ 请先填入 ADMIN_TOKEN"); return; }
    const tags = tagsEl.value.split(",").map((s) => s.trim()).filter(Boolean);
    const payload = {
      section: secEl.value,
      slug: slugEl.value.trim(),
      title: titleEl.value.trim(),
      description: descEl.value.trim(),
      tags,
      cover: coverEl.value.trim(),
      content: contentEl.value
    };
    setStatus("💾 正在保存文章、重建 Hugo 并同步 Milvus...");
    try {
      const resp = await fetch(`${API}/posts`, {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-Admin-Token": token },
        body: JSON.stringify(payload)
      });
      const data = await resp.json();
      if (!resp.ok) { setStatus(`⚠️ ${data.error || "保存失败"}`); return; }
      currentPath = data.post?.path || "";
      delBtn.style.display = "inline-flex";
      const hugoOk = data.hugo?.ok ? "Hugo ✅" : `Hugo ⚠️(${data.hugo?.error || ""})`;
      const idxOk = data.index?.ok ? "Milvus ✅" : `Milvus ⚠️(${data.index?.error || ""})`;
      setStatus(`✅ 发布成功 ${currentPath} | ${hugoOk} | ${idxOk}`);
      loadPosts();
    } catch (_) {
      setStatus("⚠️ 保存失败，请检查后端连接");
    }
  });

  delBtn.addEventListener("click", async () => {
    if (!currentPath) return;
    if (!confirm(`确认永久删除文章 ${currentPath}？`)) return;
    const token = getToken();
    setStatus(`🗑️ 正在删除 ${currentPath}...`);
    const resp = await fetch(`${API}/posts?slug=${encodeURIComponent(currentPath)}`, {
      method: "DELETE",
      headers: { "X-Admin-Token": token }
    });
    const data = await resp.json();
    if (!resp.ok) { setStatus(`⚠️ ${data.error || "删除失败"}`); return; }
    setStatus(`✅ 已删除 ${currentPath} 并清理向量`);
    clearEditor();
    loadPosts();
  });

  if (tokenEl.value) loadPosts();
})();
