package handler

import (
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"my-blog-api/internal/config"
	"my-blog-api/internal/embed"
	"my-blog-api/internal/indexer"
	"my-blog-api/internal/llm"
	"my-blog-api/internal/milvus"
	"my-blog-api/internal/publishing"
	"my-blog-api/internal/store"
)

type Handler struct {
	cfg      config.Config
	store    *store.SQLiteStore
	embedder *embed.DoubaoClient
	milvus   *milvus.Client
	llm      *llm.DeepSeekClient
	indexer  *indexer.Indexer
	editor   publishing.Editor
	editing  chan struct{}
}

func New(
	cfg config.Config,
	st *store.SQLiteStore,
	emb *embed.DoubaoClient,
	mv *milvus.Client,
	ds *llm.DeepSeekClient,
	idx *indexer.Indexer,
) *Handler {
	return &Handler{
		cfg:      cfg,
		store:    st,
		embedder: emb,
		milvus:   mv,
		llm:      ds,
		indexer:  idx,
		editor: publishing.Editor{
			ContentDir: cfg.ContentDir, HugoRoot: cfg.HugoRoot,
			HugoBin: cfg.HugoBin, PublishDir: cfg.HugoPublishDir,
		},
		editing: make(chan struct{}, 1),
	}
}

// 注册路由
func (h *Handler) RegisterRoutes(r *gin.Engine) {
	api := r.Group("/api")
	api.GET("/health", h.Health)   // 检查健康状态
	api.GET("/stats", h.SiteStats) // 统计全站帖子信息

	api.GET("/posts/meta", h.GetPostMeta) // 获取文章元数据(点赞量,slug...)
	api.POST("/posts/view", h.IncView)    // 增加浏览量
	api.POST("/posts/like", h.ToggleLike) // 改变投票方向
	api.GET("/posts/top", h.TopPosts)     // 刷新热榜
	api.GET("/posts/related", h.Related)  // 相关文章

	chatLimit := limitPerIP(10)
	api.POST("/search", limitPerIP(30), limitJSONBody, h.Search) // 向量搜索
	api.POST("/chat", chatLimit, limitJSONBody, h.Chat)          // 聊天
	api.POST("/chat/stream", chatLimit, limitJSONBody, h.ChatStream)

	api.GET("/comments", limitPerIP(60), h.ListComments)                 //	查询评论
	api.POST("/comments", limitPerIP(5), limitJSONBody, h.CreateComment) // 发布评论
	api.GET("/moments", h.ListMoments)                                   // 碎碎念

	// 开发者相关
	admin := api.Group("/admin", h.requireAdmin)
	admin.POST("/reindex", h.Reindex)              // 同步milvus
	admin.DELETE("/comments/:id", h.DeleteComment) // 删除评论
	admin.POST("/moments", limitJSONBody, h.CreateMoment)
	admin.DELETE("/moments", h.DeleteMoment)
	// 文章管理
	admin.GET("/posts", h.AdminPosts) // 获取文章列表或者单个文章详情
	admin.POST("/posts", h.serializeContentChanges, h.SavePost)
	admin.DELETE("/posts", h.serializeContentChanges, h.DeletePost) // 删除文章
	admin.POST("/upload", h.serializeContentChanges, h.UploadImage) // 加载图片
}

// Health 报告 SQLite、Milvus 和模型客户端的就绪状态。
func (h *Handler) Health(c *gin.Context) {
	milvusStatus := "ok"
	milvusErr := ""
	if err := h.milvus.Ping(c.Request.Context()); err != nil {
		milvusStatus = "disconnected"
		milvusErr = err.Error()
	}
	c.JSON(http.StatusOK, gin.H{
		"status":              "ok",
		"worldline":           "1.048596",
		"sqlite":              "ok",
		"milvus":              milvusStatus,
		"milvus_error":        milvusErr,
		"doubao_embed_ready":  h.embedder.Configured(),
		"deepseek_chat_ready": h.llm.Configured(),
	})
}

// SiteStats 查询全站文章、阅读和点赞总数。
func (h *Handler) SiteStats(c *gin.Context) {
	st, err := h.store.GetSiteStats()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, st)
}

// GetPostMeta 查询文章阅读量、点赞数和当前 IP 的点赞状态。
func (h *Handler) GetPostMeta(c *gin.Context) {
	slug := normalizeSlug(c.Query("slug"))
	if slug == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少 slug 参数"})
		return
	}
	meta, err := h.store.GetPostMeta(slug, c.ClientIP())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, meta)
}

// IncView 增加指定文章的阅读次数。
func (h *Handler) IncView(c *gin.Context) {
	var req struct {
		Slug  string `json:"slug"`
		Title string `json:"title"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的请求体"})
		return
	}
	slug := normalizeSlug(req.Slug)
	if slug == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "slug 不能为空"})
		return
	}
	if !isTrackableArticleSlug(slug) {
		c.JSON(http.StatusOK, gin.H{"slug": slug, "views": 0})
		return
	}
	views, err := h.store.IncView(slug, strings.TrimSpace(req.Title))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"slug": slug, "views": views})
}

// ToggleLike 切换当前 IP 对文章的点赞状态。
func (h *Handler) ToggleLike(c *gin.Context) {
	var req struct {
		Slug  string `json:"slug"`
		Title string `json:"title"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的请求体"})
		return
	}
	slug := normalizeSlug(req.Slug)
	if slug == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "slug 不能为空"})
		return
	}
	meta, err := h.store.ToggleLike(slug, strings.TrimSpace(req.Title), c.ClientIP())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, meta)
}

// TopPosts 按阅读量和点赞数计算热门文章榜单。
func (h *Handler) TopPosts(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "5"))
	list, err := h.store.GetTopPosts(limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, list)
}

// Search 向量化关键词并返回按文章聚合的匹配结果。
func (h *Handler) Search(c *gin.Context) {
	var req struct {
		Query string `json:"query"`
		TopK  int    `json:"top_k"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Query) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入检索内容"})
		return
	}
	// 1. 优先检查 Milvus 是否连通 连不上明确告知
	if err := h.milvus.Ping(c.Request.Context()); err != nil {
		log.Printf("Milvus连接失败:%v", err)
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error":  "Milvus 未连接：请检查 Docker 中是否已启动其中一个 milvus-1 容器（端口 19530）",
			"detail": err.Error(),
		})
		return
	}

	// 2. 用豆包向量模型将查询词转向量(后续可以根据近似值输出)
	vec, err := h.embedder.EmbedText(c.Request.Context(), req.Query)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}

	// 3. 在 Milvus 中执行 COSINE 相似度检索
	hits, err := h.milvus.Search(c.Request.Context(), vec, req.TopK)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Milvus 检索失败（可能尚未执行 /api/admin/reindex 建库）: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, hits)
}

// Reindex 触发文章增量同步，force=true 时重新计算全部文章分块。
func (h *Handler) Reindex(c *gin.Context) {
	force := c.Query("force") == "true"
	res, err := h.indexer.SyncAll(c.Request.Context(), force)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, res)
}

// Related 通过文章的现有向量推荐其他文章。
func (h *Handler) Related(c *gin.Context) {
	slug := publicPostSlug(c.Query("slug"))
	if slug == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供有效的文章 slug"})
		return
	}
	limit, err := strconv.Atoi(c.DefaultQuery("limit", "3"))
	if err != nil || limit < 1 || limit > 20 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "limit 必须是 1 至 20 的整数"})
		return
	}
	hits, err := h.milvus.Related(c.Request.Context(), slug, limit)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "无法获取关联推荐: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, hits)
}

// 分割slug -->  /tech/
func normalizeSlug(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	if !strings.HasSuffix(s, "/") {
		s = s + "/"
	}
	return s
}

func publicPostSlug(raw string) string {
	slug := normalizeSlug(raw)
	if len(slug) > 2048 || strings.HasPrefix(slug, "//") || strings.ContainsAny(slug, "\\?#\x00\r\n\t") {
		return ""
	}
	return slug
}

func isTrackableArticleSlug(slug string) bool {
	switch slug {
	case "", "/", "/admin/", "/moments/", "/collections/", "/about/", "/archives/":
		return false
	}
	for _, prefix := range []string{"/admin/", "/tags/", "/categories/"} {
		if strings.HasPrefix(slug, prefix) {
			return false
		}
	}
	return true
}
