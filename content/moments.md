---
title: "实验室动态"
description: "未来道具研究所的日常碎碎念与实验进度时间轴"
date: 2026-12-23
comments: false
---

<div class="lab-moments-app" id="lab-moments-app">
  <div class="lab-moments-toolbar">
    <span class="lab-section-eyebrow" style="margin:0">LAB TIMELINE // 碎碎念</span>
    <button type="button" class="lab-ghost-btn" id="lab-moments-admin-toggle">🔑 管理员发布</button>
  </div>
  <div class="lab-moments-composer" id="lab-moments-composer" style="display:none">
    <div class="lab-comment-row">
      <input type="password" class="lab-input" id="lab-moments-token" placeholder="填入 X-Admin-Token（本地记住）" />
      <button type="button" class="lab-primary-btn" id="lab-moments-post-btn">发布动态 →</button>
    </div>
    <textarea class="lab-textarea" id="lab-moments-input" rows="3" placeholder="记录此刻的想法、踩坑进展或番剧吐槽..." maxlength="4000"></textarea>
    <div class="lab-form-msg" id="lab-moments-msg"></div>
  </div>
  <div class="lab-timeline" id="lab-moments-list">
    <div class="lab-search-hint">正在读取世界线动态...</div>
  </div>
  <button type="button" class="lab-ghost-btn" id="lab-moments-more" style="display:none">加载更早动态</button>
</div>

<script src="/js/lab-moments.js" defer></script>
