(() => {
  // === 基础配置：换模型或改 Go 后端地址只需改这里 ===
  const CONFIG = {
    modelSrc: "/models/kurisu.glb",
    apiBase: "http://localhost:8080/api",
    quotes: [
      "El Psy Kongroo. 今天想查哪份实验记录？",
      "别乱戳了，快去看知识库笔记！",
      "点击下方「搜知识库」或按 Alt+K 就能问我。",
      "世界线变动率：1.048596%，一切正常。",
      "哼，才不是特意留在这里陪你写代码的呢。"
    ]
  };

  if (document.getElementById("lab-mascot-dock")) return;

  // 1. 注入右下角 3D 助手看板娘
  const dock = document.createElement("div");
  dock.id = "lab-mascot-dock";
  dock.innerHTML = `
    <div id="lab-mascot-bubble"></div>
    <div id="lab-mascot-stage">
      <button id="lab-mascot-restore" title="呼出 3D 助手">🧪</button>
      <model-viewer
        id="lab-mascot-viewer"
        src="${CONFIG.modelSrc}"
        camera-controls
        disable-zoom
        auto-rotate
        rotation-per-second="8deg"
        exposure="1.08"
        shadow-intensity="0.35"
        camera-orbit="0deg 85deg 112%"
        min-camera-orbit="auto 70deg auto"
        max-camera-orbit="auto 95deg auto"
        interaction-prompt="none">
      </model-viewer>
      <div class="mascot-actions">
        <button class="mascot-pill-btn" id="lab-open-search">🔍 搜知识库</button>
        <button class="mascot-pill-btn" id="lab-toggle-mascot" title="收起助手">－</button>
      </div>
    </div>
  `;
  document.body.appendChild(dock);

  // 2. 注入向量检索 & DeepSeek 流式助手弹窗
  const overlay = document.createElement("div");
  overlay.id = "lab-search-overlay";
  overlay.innerHTML = `
    <div class="lab-search-modal">
      <div class="lab-search-header">
        <span>🧪</span>
        <input class="lab-search-input" id="lab-search-input" placeholder="输入问题按回车（支持 Milvus 向量检索 / DeepSeek 流式问答）..." />
        <button class="lab-mode-btn" id="lab-mode-toggle" title="切换检索模式">向量检索</button>
        <button class="lab-search-close" id="lab-search-close">✕</button>
      </div>
      <div class="lab-search-body" id="lab-search-results">
        <div class="lab-search-hint">
          快捷键 <b>Alt + K</b> 随时呼出。<br/>
          支持 <b>豆包向量 + Milvus</b> 语义检索，点击右上角可切到 <b>问 DeepSeek（流式打字机）</b> 模式。
        </div>
      </div>
    </div>
  `;
  document.body.appendChild(overlay);

  const bubble = document.getElementById("lab-mascot-bubble");
  const stage = document.getElementById("lab-mascot-stage");
  const viewer = document.getElementById("lab-mascot-viewer");
  const searchInput = document.getElementById("lab-search-input");
  const resultsBox = document.getElementById("lab-search-results");
  const modeBtn = document.getElementById("lab-mode-toggle");

  let bubbleTimer = null;
  let quoteIndex = 0;
  let searchMode = "vector"; // "vector" | "chat"
  let chatAbort = null;

  function showBubble(text, duration = 3500) {
    bubble.textContent = text;
    bubble.classList.add("show");
    clearTimeout(bubbleTimer);
    bubbleTimer = setTimeout(() => bubble.classList.remove("show"), duration);
  }

  viewer.addEventListener("click", () => {
    showBubble(CONFIG.quotes[quoteIndex % CONFIG.quotes.length]);
    quoteIndex++;
  });

  const setCollapsed = (collapsed) => {
    stage.classList.toggle("collapsed", collapsed);
    localStorage.setItem("lab_mascot_collapsed", collapsed ? "1" : "0");
    if (collapsed) bubble.classList.remove("show");
  };
  if (localStorage.getItem("lab_mascot_collapsed") === "1") setCollapsed(true);

  document.getElementById("lab-toggle-mascot").addEventListener("click", () => setCollapsed(true));
  document.getElementById("lab-mascot-restore").addEventListener("click", () => {
    setCollapsed(false);
    showBubble("我回来了，有什么要查的？");
  });

  const openSearch = () => {
    overlay.classList.add("open");
    setTimeout(() => searchInput.focus(), 50);
  };
  const closeSearch = () => {
    overlay.classList.remove("open");
    if (chatAbort) {
      chatAbort.abort();
      chatAbort = null;
    }
  };

  document.getElementById("lab-open-search").addEventListener("click", openSearch);
  const navSearchBtn = document.getElementById("lab-nav-search-btn");
  if (navSearchBtn) navSearchBtn.addEventListener("click", openSearch);
  document.getElementById("lab-search-close").addEventListener("click", closeSearch);
  overlay.addEventListener("click", (e) => {
    if (e.target === overlay) closeSearch();
  });

  modeBtn.addEventListener("click", () => {
    searchMode = searchMode === "vector" ? "chat" : "vector";
    modeBtn.textContent = searchMode === "vector" ? "向量检索" : "问 DeepSeek";
    modeBtn.classList.toggle("chat-active", searchMode === "chat");
    searchInput.placeholder =
      searchMode === "vector"
        ? "输入关键词按回车（豆包向量 + Milvus 检索）..."
        : "向红莉栖提问按回车（Milvus 召回 + DeepSeek 流式回答）...";
    searchInput.focus();
  });

  // 顶部辉光管世界线变动率彩蛋
  const nixieBadge = document.getElementById("lab-nixie-badge");
  if (nixieBadge) {
    const lines = ["1.048596", "0.571024", "1.130205", "0.337187", "1.048596"];
    let lineIdx = 0;
    nixieBadge.addEventListener("click", () => {
      lineIdx = (lineIdx + 1) % lines.length;
      nixieBadge.textContent = lines[lineIdx];
      showBubble(`世界线已收束至 ${lines[lineIdx]}%`, 2400);
    });
  }

  window.addEventListener("keydown", (e) => {
    if (e.altKey && e.key.toLowerCase() === "k") {
      e.preventDefault();
      openSearch();
    } else if (e.key === "Escape") {
      closeSearch();
      document.body.classList.remove("lab-pure-view");
    }
  });

  // 2.5 纯享赏图模式开关 & 下滑揭幕按钮 & HUD 滚动自适应
  const exitPureBtn = document.createElement("button");
  exitPureBtn.id = "lab-exit-pure-view";
  exitPureBtn.type = "button";
  exitPureBtn.textContent = "✕ 退出纯享赏图 (Esc)";
  document.body.appendChild(exitPureBtn);

  const togglePureView = (on) => {
    document.body.classList.toggle("lab-pure-view", on);
    if (on) window.scrollTo({ top: 0, behavior: "smooth" });
  };
  const pureBtn = document.getElementById("lab-pure-view-btn");
  if (pureBtn) pureBtn.addEventListener("click", () => togglePureView(true));
  exitPureBtn.addEventListener("click", () => togglePureView(false));

  const scrollCue = document.getElementById("lab-scroll-cue");
  if (scrollCue) {
    scrollCue.addEventListener("click", () => {
      const content = document.getElementById("content");
      if (content) content.scrollIntoView({ behavior: "smooth" });
    });
  }

  const headerNav = document.getElementById("header-nav");
  if (headerNav) {
    const syncNavScroll = () => {
      headerNav.classList.toggle("scrolled", window.scrollY > 120);
    };
    syncNavScroll();
    window.addEventListener("scroll", syncNavScroll, { passive: true });
  }

  // 回车触发向量检索 或 DeepSeek SSE 流式问答
  searchInput.addEventListener("keydown", async (e) => {
    if (e.key !== "Enter") return;
    const query = searchInput.value.trim();
    if (!query) return;

    if (searchMode === "vector") {
      resultsBox.innerHTML = `<div class="lab-search-hint">正在跨世界线检索「${escapeHtml(query)}」...</div>`;
      try {
        const resp = await fetch(`${CONFIG.apiBase}/search`, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ query, top_k: 5 })
        });
        const data = await resp.json();
        if (resp.status === 429) {
          resultsBox.innerHTML = `<div class="lab-search-hint">⏳ 检索太频繁啦，请稍等几秒再试～</div>`;
          return;
        }
        if (!resp.ok) {
          resultsBox.innerHTML = `<div class="lab-search-hint">⚠️ ${escapeHtml(data.error || "检索失败")}</div>`;
          return;
        }
        if (!Array.isArray(data) || data.length === 0) {
          resultsBox.innerHTML = `<div class="lab-search-hint">没有找到相关笔记，换个关键词试试？</div>`;
          return;
        }
        resultsBox.innerHTML = data
          .map(
            (item) => `
            <a class="lab-search-item" href="${item.slug}">
              <div class="lab-search-item-title">${escapeHtml(item.title)} <span class="lab-score">${(item.score * 100).toFixed(1)}%</span></div>
              <div class="lab-search-item-snippet">${escapeHtml(item.snippet || "")}</div>
            </a>`
          )
          .join("");
      } catch (_) {
        resultsBox.innerHTML = `<div class="lab-search-hint">⚠️ 连不上 Go 后端（<code>${CONFIG.apiBase}</code>），请先在 <code>server/</code> 运行 <code>go run .</code>。</div>`;
      }
    } else {
      await runStreamChat(query);
    }
  });

  // 轻量安全的 Markdown 渲染（先转义 HTML 防止 XSS，再渲染加粗、行内代码、代码块与列表）
  function renderChatMarkdown(raw) {
    if (!raw) return "";
    const codeBlocks = [];
    let text = escapeHtml(raw).replace(/```[\w-]*\n?([\s\S]*?)```/g, (_, code) => {
      const idx = codeBlocks.length;
      codeBlocks.push(`<pre class="lab-chat-pre"><code>${code.trim()}</code></pre>`);
      return `@@CODEBLOCK_${idx}@@`;
    });
    text = text.replace(/`([^`\n]+)`/g, "<code>$1</code>");
    text = text.replace(/\*\*([^*\n]+)\*\*/g, "<strong>$1</strong>");
    const lines = text.split("\n");
    const out = [];
    let inList = false;
    for (const line of lines) {
      const m = line.match(/^\s*[-*]\s+(.*)$/);
      if (m) {
        if (!inList) {
          out.push('<ul class="lab-chat-list">');
          inList = true;
        }
        out.push(`<li>${m[1]}</li>`);
      } else {
        if (inList) {
          out.push("</ul>");
          inList = false;
        }
        if (line.trim() === "") out.push('<div class="lab-chat-gap"></div>');
        else out.push(`<div>${line}</div>`);
      }
    }
    if (inList) out.push("</ul>");
    let html = out.join("");
    codeBlocks.forEach((blk, idx) => {
      html = html.replace(`@@CODEBLOCK_${idx}@@`, blk);
    });
    return html;
  }

  // 解析后端 POST /api/chat/stream 的 SSE 事件（sources / delta / done / error）
  async function runStreamChat(question) {
    if (chatAbort) chatAbort.abort();
    chatAbort = new AbortController();

    resultsBox.innerHTML = `
      <div class="lab-chat-answer" id="lab-stream-answer"><span class="lab-stream-cursor">▍</span></div>
      <div class="lab-chat-refs" id="lab-stream-refs" style="display:none"></div>
    `;
    const answerEl = document.getElementById("lab-stream-answer");
    const refsEl = document.getElementById("lab-stream-refs");

    let fullText = "";
    try {
      const resp = await fetch(`${CONFIG.apiBase}/chat/stream`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ question, top_k: 3 }),
        signal: chatAbort.signal
      });

      if (!resp.ok) {
        let msg = `HTTP ${resp.status}`;
        try {
          const errJson = await resp.json();
          msg = errJson.error || msg;
        } catch (_) {}
        if (resp.status === 429) msg = "提问频率太快了，休息几秒再问红莉栖吧～";
        answerEl.innerHTML = `<div class="lab-search-hint">⚠️ ${escapeHtml(msg)}</div>`;
        return;
      }

      const reader = resp.body.getReader();
      const decoder = new TextDecoder("utf-8");
      let buffer = "";

      while (true) {
        const { value, done } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });

        const frames = buffer.split("\n\n");
        buffer = frames.pop() || "";

        for (const frame of frames) {
          if (!frame.trim() || frame.startsWith(":")) continue;
          let eventName = "message";
          let dataLine = "";
          for (const line of frame.split("\n")) {
            if (line.startsWith("event:")) eventName = line.slice(6).trim();
            else if (line.startsWith("data:")) dataLine += line.slice(5).trim();
          }
          if (!dataLine) continue;
          let payload = {};
          try { payload = JSON.parse(dataLine); } catch (_) { continue; }

          if (eventName === "sources" && Array.isArray(payload.sources) && payload.sources.length) {
            refsEl.style.display = "block";
            refsEl.innerHTML =
              "参考世界线档案：" +
              payload.sources.map((s) => `<a href="${s.slug}">${escapeHtml(s.title)}</a>`).join(" · ");
          } else if (eventName === "delta" && payload.delta) {
            fullText += payload.delta;
            answerEl.innerHTML = `${renderChatMarkdown(fullText)}<span class="lab-stream-cursor">▍</span>`;
            resultsBox.scrollTop = resultsBox.scrollHeight;
          } else if (eventName === "error") {
            answerEl.innerHTML = `${renderChatMarkdown(fullText)}<div class="lab-search-hint" style="margin-top:8px">⚠️ ${escapeHtml(payload.error || "流式响应中断")}</div>`;
          } else if (eventName === "done") {
            answerEl.innerHTML = renderChatMarkdown(fullText) || "（未收到内容）";
          }
        }
      }
      if (fullText) {
        answerEl.innerHTML = renderChatMarkdown(fullText);
      }
    } catch (err) {
      if (err.name === "AbortError") return;
      answerEl.innerHTML = `<div class="lab-search-hint">⚠️ 连不上 Go 后端流式接口（<code>${CONFIG.apiBase}/chat/stream</code>）。</div>`;
    }
  }

  // 判断是否为需要挂载「点赞 + 关联推荐 + 评论」的正文文章页
  function isPostPage() {
    const slug = window.location.pathname;
    const excluded = ["/", "/archives/", "/collections/", "/moments/", "/admin/", "/about/", "/tags/", "/categories/"];
    if (excluded.some((p) => slug === p || (p !== "/" && slug.startsWith(p)))) return false;
    return !!document.querySelector("article.h-entry, .article-inner");
  }

  // 3. 文章页自动挂载：阅读量 & 点赞 + 关联世界线推荐 + 访客评论区
  async function mountPostModules() {
    if (!isPostPage()) return;
    const article = document.querySelector("article.h-entry, .article-inner");
    const slug = window.location.pathname;
    const titleEl = document.querySelector("#header-title h1, .article-title");
    const title = titleEl ? titleEl.textContent.trim() : document.title;

    // 3.1 阅读量 + 点赞条
    const bar = document.createElement("div");
    bar.className = "lab-engage-bar";
    bar.innerHTML = `
      <span class="lab-engage-views">👁️ 阅读 <b id="lab-view-count">--</b></span>
      <button type="button" class="lab-like-btn" id="lab-like-btn">
        <span id="lab-like-icon">🤍</span> 点赞 <b id="lab-like-count">--</b>
      </button>
    `;
    article.appendChild(bar);

    const viewEl = document.getElementById("lab-view-count");
    const likeBtn = document.getElementById("lab-like-btn");
    const likeIcon = document.getElementById("lab-like-icon");
    const likeCountEl = document.getElementById("lab-like-count");

    const renderLike = (likes, liked) => {
      likeCountEl.textContent = likes;
      likeIcon.textContent = liked ? "❤️" : "🤍";
      likeBtn.classList.toggle("liked", !!liked);
    };

    fetch(`${CONFIG.apiBase}/posts/view`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ slug, title })
    })
      .then((r) => r.json())
      .then((d) => { if (d && typeof d.views === "number") viewEl.textContent = d.views; })
      .catch(() => {});

    fetch(`${CONFIG.apiBase}/posts/meta?slug=${encodeURIComponent(slug)}`)
      .then((r) => (r.ok ? r.json() : null))
      .then((meta) => {
        if (!meta) return;
        if (viewEl.textContent === "--") viewEl.textContent = meta.views ?? 0;
        renderLike(meta.likes ?? 0, meta.liked);
      })
      .catch(() => {});

    likeBtn.addEventListener("click", async () => {
      try {
        const resp = await fetch(`${CONFIG.apiBase}/posts/like`, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ slug, title })
        });
        if (!resp.ok) return;
        const res = await resp.json();
        renderLike(res.likes, res.liked);
        showBubble(res.liked ? "哼，算你识货！(点赞 +1)" : "居然取消点赞了？", 2200);
      } catch (_) {}
    });

    // 3.2 关联世界线推荐（GET /api/posts/related）
    mountRelatedPosts(article, slug);

    // 3.3 访客评论区（GET/POST /api/comments + DELETE /api/admin/comments/:id）
    mountComments(article, slug);
  }

  async function mountRelatedPosts(container, slug) {
    try {
      const resp = await fetch(`${CONFIG.apiBase}/posts/related?slug=${encodeURIComponent(slug)}&limit=3`);
      if (!resp.ok) return;
      const hits = await resp.json();
      if (!Array.isArray(hits) || hits.length === 0) return;

      const sec = document.createElement("section");
      sec.className = "lab-related-section";
      sec.innerHTML = `
        <div class="lab-section-eyebrow">RELATED WORLDLINES // 关联世界线推荐</div>
        <div class="lab-related-grid">
          ${hits
            .map(
              (h) => `
              <a class="lab-related-card" href="${h.slug}">
                <div class="lab-related-head">
                  <span class="lab-related-title">${escapeHtml(h.title || h.slug)}</span>
                  <span class="lab-score">${(h.score * 100).toFixed(0)}%</span>
                </div>
                <p class="lab-related-snippet">${escapeHtml(h.snippet || "")}</p>
              </a>`
            )
            .join("")}
        </div>
      `;
      container.appendChild(sec);
    } catch (_) {}
  }

  function mountComments(container, slug) {
    const sec = document.createElement("section");
    sec.className = "lab-comments-section";
    sec.innerHTML = `
      <div class="lab-section-eyebrow">LAB COMMENTS // 观测者留言</div>
      <form class="lab-comment-form" id="lab-comment-form">
        <div class="lab-comment-row">
          <input class="lab-input" id="lab-comment-author" placeholder="你的代号 / 昵称（1~60字）" maxlength="60" required />
          <button type="submit" class="lab-primary-btn" id="lab-comment-submit">发射信号 →</button>
        </div>
        <textarea class="lab-textarea" id="lab-comment-content" rows="3" placeholder="写下你的想法、补充或吐槽..." maxlength="2000" required></textarea>
        <div class="lab-form-msg" id="lab-comment-msg"></div>
      </form>
      <div class="lab-comment-list" id="lab-comment-list">
        <div class="lab-search-hint">正在接收留言记录...</div>
      </div>
      <button type="button" class="lab-ghost-btn" id="lab-comment-more" style="display:none">加载更早留言</button>
    `;
    container.appendChild(sec);

    const listEl = document.getElementById("lab-comment-list");
    const moreBtn = document.getElementById("lab-comment-more");
    const msgEl = document.getElementById("lab-comment-msg");
    const authorInput = document.getElementById("lab-comment-author");
    const contentInput = document.getElementById("lab-comment-content");

    const savedAuthor = localStorage.getItem("lab_comment_author");
    if (savedAuthor) authorInput.value = savedAuthor;

    let oldestID = null;
    const pageSize = 10;
    const adminToken = () => localStorage.getItem("lab_admin_token") || "";

    const renderCommentItem = (c) => {
      const delBtn = adminToken()
        ? `<button type="button" class="lab-del-mini" data-del-comment="${c.id}">删除</button>`
        : "";
      return `
        <div class="lab-comment-item" data-comment-id="${c.id}">
          <div class="lab-comment-meta">
            <span class="lab-comment-author">${escapeHtml(c.author)}</span>
            <span class="lab-comment-time">${formatTime(c.created_at)}</span>
            ${delBtn}
          </div>
          <div class="lab-comment-body">${escapeHtml(c.content).replace(/\n/g, "<br/>")}</div>
        </div>
      `;
    };

    async function loadComments(append = false) {
      try {
        let url = `${CONFIG.apiBase}/comments?slug=${encodeURIComponent(slug)}&limit=${pageSize}`;
        if (append && oldestID) url += `&before_id=${oldestID}`;
        const resp = await fetch(url);
        if (!resp.ok) throw new Error("load failed");
        const items = await resp.json();

        if (!append) listEl.innerHTML = "";
        if (!Array.isArray(items) || items.length === 0) {
          if (!append) listEl.innerHTML = `<div class="lab-search-hint">还没有留言，来当第一位观测者吧～</div>`;
          moreBtn.style.display = "none";
          return;
        }
        oldestID = items[items.length - 1].id;
        listEl.insertAdjacentHTML("beforeend", items.map(renderCommentItem).join(""));
        moreBtn.style.display = items.length >= pageSize ? "inline-flex" : "none";
      } catch (_) {
        if (!append) listEl.innerHTML = `<div class="lab-search-hint">评论服务未启动（启动 Go 后端后自动显示）。</div>`;
      }
    }

    moreBtn.addEventListener("click", () => loadComments(true));

    listEl.addEventListener("click", async (e) => {
      const btn = e.target.closest("[data-del-comment]");
      if (!btn) return;
      const id = btn.getAttribute("data-del-comment");
      if (!confirm("确认删除这条评论？")) return;
      const resp = await fetch(`${CONFIG.apiBase}/admin/comments/${id}`, {
        method: "DELETE",
        headers: { "X-Admin-Token": adminToken() }
      });
      if (resp.ok) {
        btn.closest(".lab-comment-item")?.remove();
      } else {
        alert("删除失败，请检查管理员 Token");
      }
    });

    document.getElementById("lab-comment-form").addEventListener("submit", async (e) => {
      e.preventDefault();
      const author = authorInput.value.trim();
      const content = contentInput.value.trim();
      if (!author || !content) return;
      msgEl.textContent = "发射中...";
      try {
        const resp = await fetch(`${CONFIG.apiBase}/comments`, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ slug, author, content })
        });
        const data = await resp.json();
        if (resp.status === 429) {
          msgEl.textContent = "⏳ 发言太快了，稍微歇一会儿再发～";
          return;
        }
        if (!resp.ok) {
          msgEl.textContent = `⚠️ ${data.error || "发送失败"}`;
          return;
        }
        localStorage.setItem("lab_comment_author", author);
        contentInput.value = "";
        msgEl.textContent = "✅ 留言已收束到当前世界线！";
        if (listEl.querySelector(".lab-search-hint")) listEl.innerHTML = "";
        listEl.insertAdjacentHTML("afterbegin", renderCommentItem(data));
        showBubble("收到一条新留言，我帮你记下来啦！", 2600);
      } catch (_) {
        msgEl.textContent = "⚠️ 无法连接到后端评论接口";
      }
    });

    loadComments(false);
  }

  function isPublicArticleSlug(slug) {
    if (!slug) return false;
    const excluded = ["/", "/archives/", "/collections/", "/moments/", "/admin/", "/about/", "/tags/", "/categories/"];
    return !excluded.some((p) => slug === p || (p !== "/" && slug.startsWith(p)));
  }

  // 4. 侧边栏自动挂载「LAB METRICS // 观测数据」与「HOT ARCHIVES // 热门档案 Top 5」
  async function mountHotRanking() {
    const stackCard = document.querySelector(".lab-stack-card");
    if (!stackCard) return;

    let anchor = stackCard;

    try {
      const [statsResp, topResp] = await Promise.all([
        fetch(`${CONFIG.apiBase}/stats`).catch(() => null),
        fetch(`${CONFIG.apiBase}/posts/top?limit=10`).catch(() => null)
      ]);

      if (statsResp && statsResp.ok) {
        const st = await statsResp.json();
        const metricsBox = document.createElement("div");
        metricsBox.className = "lab-metrics-card";
        metricsBox.innerHTML = `
          <div class="lab-stack-title">LAB METRICS // 观测数据</div>
          <div class="lab-metrics-grid">
            <div class="lab-metric-cell">
              <div class="lab-metric-num">${st.total_posts ?? 0}</div>
              <div class="lab-metric-label">收录档案</div>
            </div>
            <div class="lab-metric-cell">
              <div class="lab-metric-num">${st.total_views ?? 0}</div>
              <div class="lab-metric-label">累计观测</div>
            </div>
            <div class="lab-metric-cell">
              <div class="lab-metric-num is-like">${st.total_likes ?? 0}</div>
              <div class="lab-metric-label">收到点赞</div>
            </div>
          </div>
        `;
        anchor.insertAdjacentElement("afterend", metricsBox);
        anchor = metricsBox;
      }

      if (topResp && topResp.ok) {
        const rawItems = await topResp.json();
        const items = Array.isArray(rawItems)
          ? rawItems.filter((item) => isPublicArticleSlug(item.slug)).slice(0, 5)
          : [];
        if (items.length === 0) return;

        const box = document.createElement("div");
        box.className = "lab-hot-card";
        box.innerHTML = `
          <div class="lab-stack-title">HOT ARCHIVES // 热门档案</div>
          <div class="lab-hot-list">
            ${items
              .map(
                (item, idx) => `
                <a class="lab-hot-item" href="${item.slug}">
                  <span class="lab-hot-rank">0${idx + 1}</span>
                  <span class="lab-hot-title">${escapeHtml(item.title || item.slug)}</span>
                  <span class="lab-hot-metrics">
                    <span class="lab-hot-views">👁 ${item.views ?? 0}</span>
                    <span class="lab-hot-stat">♥ ${item.likes ?? 0}</span>
                  </span>
                </a>`
              )
              .join("")}
          </div>
        `;
        anchor.insertAdjacentElement("afterend", box);
      }
    } catch (_) {}
  }

  // 5. 顶部头图动效：电影级呼吸推镜 + 鼠标微视差 + 黄昏光斑粒子
  function mountHeroAtmosphere() {
    const header = document.getElementById("header");
    if (!header) return;

    const heroImg = Array.from(header.querySelectorAll(":scope > img")).find(
      (img) => img.style.visibility !== "hidden" && img.getAttribute("src")
    );
    const titleBox = document.getElementById("header-outer");

    const canvas = document.createElement("canvas");
    canvas.id = "lab-hero-particles";
    header.appendChild(canvas);
    const ctx = canvas.getContext("2d");

    let cw = 0;
    let ch = 0;
    const resizeCanvas = () => {
      const rect = header.getBoundingClientRect();
      cw = canvas.width = Math.max(1, Math.floor(rect.width));
      ch = canvas.height = Math.max(1, Math.floor(rect.height));
    };
    resizeCanvas();
    window.addEventListener("resize", resizeCanvas);

    const palette = [
      "rgba(255, 182, 92,",
      "rgba(255, 228, 178,",
      "rgba(255, 128, 86,",
      "rgba(120, 232, 224,"
    ];
    const particles = Array.from({ length: 28 }, (_, i) => ({
      x: Math.random() * cw,
      y: Math.random() * ch,
      r: 1.2 + Math.random() * 2.8,
      vx: (Math.random() - 0.5) * 0.25,
      vy: -(0.18 + Math.random() * 0.35),
      phase: Math.random() * Math.PI * 2,
      color: palette[i % palette.length]
    }));

    let targetMX = 0;
    let targetMY = 0;
    let curMX = 0;
    let curMY = 0;
    let inView = true;

    const visObserver = new IntersectionObserver(
      (entries) => { inView = entries[0]?.isIntersecting ?? true; },
      { threshold: 0 }
    );
    visObserver.observe(header);

    window.addEventListener(
      "mousemove",
      (e) => {
        if (!inView) return;
        targetMX = (e.clientX / window.innerWidth - 0.5) * 2;
        targetMY = (e.clientY / window.innerHeight - 0.5) * 2;
      },
      { passive: true }
    );

    const startTime = performance.now();
    function tick(now) {
      if (inView) {
        const t = (now - startTime) * 0.001;
        curMX += (targetMX - curMX) * 0.06;
        curMY += (targetMY - curMY) * 0.06;

        if (heroImg) {
          const breathe = 1.045 + Math.sin(t * 0.3) * 0.022;
          const driftX = Math.sin(t * 0.2) * 5 - curMX * 12;
          const driftY = Math.cos(t * 0.16) * 4 - curMY * 8;
          heroImg.style.transform = `translate3d(${driftX.toFixed(2)}px, ${driftY.toFixed(2)}px, 0) scale(${breathe.toFixed(4)})`;
        }

        if (titleBox && !document.body.classList.contains("lab-pure-view")) {
          titleBox.style.transform = `translate3d(${(curMX * 4).toFixed(2)}px, ${(curMY * 3).toFixed(2)}px, 0)`;
        }

        ctx.clearRect(0, 0, cw, ch);
        for (const p of particles) {
          p.x += p.vx + curMX * 0.12;
          p.y += p.vy;
          p.phase += 0.02;
          if (p.y < -10) { p.y = ch + 10; p.x = Math.random() * cw; }
          if (p.x < -10) p.x = cw + 10;
          if (p.x > cw + 10) p.x = -10;

          const alpha = 0.22 + 0.45 * (0.5 + 0.5 * Math.sin(p.phase));
          const grad = ctx.createRadialGradient(p.x, p.y, 0, p.x, p.y, p.r * 3.2);
          grad.addColorStop(0, `${p.color} ${alpha.toFixed(2)})`);
          grad.addColorStop(1, `${p.color} 0)`);
          ctx.fillStyle = grad;
          ctx.beginPath();
          ctx.arc(p.x, p.y, p.r * 3.2, 0, Math.PI * 2);
          ctx.fill();
        }
      }
      requestAnimationFrame(tick);
    }
    requestAnimationFrame(tick);
  }

  function escapeHtml(str) {
    return String(str)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function formatTime(iso) {
    if (!iso) return "";
    const d = new Date(iso);
    if (isNaN(d.getTime())) return iso;
    const pad = (n) => String(n).padStart(2, "0");
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
  }

  mountPostModules();
  mountHotRanking();
  mountHeroAtmosphere();

  setTimeout(() => {
    if (!stage.classList.contains("collapsed")) showBubble(CONFIG.quotes[0], 4000);
  }, 1200);
})();
