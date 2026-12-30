package handler

import (
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

// ListComments 按文章列出评论，使用 before_id 向前翻页。
func (h *Handler) ListComments(c *gin.Context) {
	slug := publicPostSlug(c.Query("slug"))
	if slug == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供有效的文章 slug"})
		return
	}
	// 获取游标(maxID)
	limit, maxID, ok := parsePage(c)
	if !ok {
		return
	}
	comments, err := h.store.ListComments(c.Request.Context(), slug, maxID, limit)
	if err != nil {
		communityError(c, err)
		return
	}
	c.JSON(http.StatusOK, comments)
}

// CreateComment 保存访客提交的文章评论。
func (h *Handler) CreateComment(c *gin.Context) {
	var req struct {
		Slug    string `json:"slug"`
		Author  string `json:"author"`
		Content string `json:"content"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的请求体"})
		return
	}
	slug := publicPostSlug(req.Slug)
	author := strings.TrimSpace(req.Author)
	content := strings.TrimSpace(req.Content)
	if slug == "" || author == "" || content == "" ||
		utf8.RuneCountInString(author) > 60 || utf8.RuneCountInString(content) > 2000 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "需要有效的 slug、1 至 60 字的 author 和 1 至 2000 字的 content"})
		return
	}
	comment, err := h.store.CreateComment(c.Request.Context(), slug, author, content)
	if err != nil {
		communityError(c, err)
		return
	}
	c.JSON(http.StatusCreated, comment)
}

// DeleteComment 由管理员按 ID 删除评论。
func (h *Handler) DeleteComment(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id 必须是正整数"})
		return
	}
	deleted, err := h.store.DeleteComment(c.Request.Context(), id)
	respondDelete(c, deleted, err)
}

// ListMoments 按发布时间从新到旧列出碎碎念。
func (h *Handler) ListMoments(c *gin.Context) {
	limit, maxID, ok := parsePage(c)
	if !ok {
		return
	}
	moments, err := h.store.ListMoments(c.Request.Context(), maxID, limit)
	if err != nil {
		communityError(c, err)
		return
	}
	c.JSON(http.StatusOK, moments)
}

// CreateMoment 由管理员发布一条碎碎念。
func (h *Handler) CreateMoment(c *gin.Context) {
	var req struct {
		Content string `json:"content"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的请求体"})
		return
	}
	content := strings.TrimSpace(req.Content)
	if content == "" || utf8.RuneCountInString(content) > 4000 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "content 必须为 1 至 4000 字"})
		return
	}
	moment, err := h.store.CreateMoment(c.Request.Context(), content)
	if err != nil {
		communityError(c, err)
		return
	}
	c.JSON(http.StatusCreated, moment)
}

// DeleteMoment 由管理员删除查询参数 id 指定的碎碎念。
func (h *Handler) DeleteMoment(c *gin.Context) {
	id, err := strconv.ParseInt(c.Query("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id 必须是正整数"})
		return
	}
	deleted, err := h.store.DeleteMoment(c.Request.Context(), id)
	respondDelete(c, deleted, err)
}

func parsePage(c *gin.Context) (limit int, maxID int64, ok bool) {
	limit, err := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if err != nil || limit < 1 || limit > 100 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "limit 必须是 1 至 100 的整数"})
		return 0, 0, false
	}
	maxID = math.MaxInt64
	if cursor := c.Query("before_id"); cursor != "" {
		id, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil || id <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "before_id 必须是正整数"})
			return 0, 0, false
		}
		maxID = id - 1
	}
	return limit, maxID, true
}

func communityError(c *gin.Context, err error) {
	log.Printf("[WARN] %s %s SQLite 操作失败: %v", c.Request.Method, c.FullPath(), err)
	c.JSON(http.StatusInternalServerError, gin.H{"error": "暂时无法读取或保存数据"})
}

func respondDelete(c *gin.Context, deleted bool, err error) {
	switch {
	case err != nil:
		communityError(c, err)
	case !deleted:
		c.JSON(http.StatusNotFound, gin.H{"error": "记录不存在"})
	default:
		c.Status(http.StatusNoContent)
	}
}
