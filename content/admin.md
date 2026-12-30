---
title: "实验室控制台"
description: "私密在线写作、封面上传与 Milvus 索引管理台（直接访问 /admin/）"
date: 2026-12-23
comments: false
---

<div class="lab-admin-app" id="lab-admin-app">
<div class="lab-admin-topbar">
  <input type="password" class="lab-input" id="admin-token" placeholder="填入 server/.env 中的 ADMIN_TOKEN" />
  <button type="button" class="lab-primary-btn" id="admin-load-btn">连接并加载文章</button>
  <button type="button" class="lab-ghost-btn" id="admin-new-btn">＋ 新建文章</button>
  <button type="button" class="lab-ghost-btn" id="admin-reindex-btn">🔄 重建向量索引</button>
</div>
<div class="lab-form-msg" id="admin-status"></div>
<div class="lab-admin-grid">
  <aside class="lab-admin-sidebar">
    <div class="lab-section-eyebrow">POSTS // 已有文章</div>
    <div class="lab-admin-list" id="admin-post-list">
      <div class="lab-search-hint">填入 Token 后点「连接并加载文章」</div>
    </div>
  </aside>
  <div class="lab-admin-editor">
    <div class="lab-section-eyebrow">EDITOR // 在线写作与发布</div>
    <div class="lab-editor-row">
      <select class="lab-input" id="ed-section">
        <option value="tech">tech（后端与架构）</option>
        <option value="ai">ai（AI 与实验）</option>
        <option value="lab">lab（杂谈与游戏）</option>
        <option value="post">post（默认文章）</option>
      </select>
      <input class="lab-input" id="ed-slug" placeholder="slug（小写字母/数字/短横线，如 go-notes）" />
    </div>
    <input class="lab-input" id="ed-title" placeholder="文章标题" />
    <input class="lab-input" id="ed-desc" placeholder="文章摘要 description（可选）" />
    <input class="lab-input" id="ed-tags" placeholder="标签（英文逗号分隔，如 Go, Milvus, RAG）" />
    <div class="lab-editor-row">
      <input class="lab-input" id="ed-cover" placeholder="封面路径 cover（如 /images/uploads/xxx.jpg）" />
      <label class="lab-ghost-btn lab-upload-label">
        📤 上传封面图
        <input type="file" id="ed-upload-cover" accept="image/png,image/jpeg,image/gif,image/webp" hidden />
      </label>
      <label class="lab-ghost-btn lab-upload-label">
        🖼️ 插入正文图
        <input type="file" id="ed-upload-inline" accept="image/png,image/jpeg,image/gif,image/webp" hidden />
      </label>
    </div>
    <textarea class="lab-textarea lab-md-editor" id="ed-content" rows="14" placeholder="在这里写 Markdown 正文..."></textarea>
    <div class="lab-editor-actions">
      <button type="button" class="lab-primary-btn" id="ed-save-btn">💾 保存并发布（同步 Hugo + Milvus）</button>
      <button type="button" class="lab-danger-btn" id="ed-delete-btn" style="display:none">🗑️ 删除本文</button>
    </div>
  </div>
</div>
</div>

<script src="/js/lab-admin.js" defer></script>
