package handler

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"my-blog-api/internal/indexer"
	"my-blog-api/internal/publishing"
)

func (h *Handler) serializeContentChanges(c *gin.Context) {
	select {
	case h.editing <- struct{}{}:
		defer func() { <-h.editing }()
		c.Next()
	case <-c.Request.Context().Done():
		c.Abort()
	}
}

// AdminPosts 列出文章，传入 slug 时返回正文和完整 Markdown 原文。
// 查询文章列表 , 单篇文章详情
func (h *Handler) AdminPosts(c *gin.Context) {
	section, slug := c.Query("section"), c.Query("slug") // 区分功能
	if slug != "" {                                      // Role1: 查询单篇post
		post, err := h.editor.GetPost(section, slug)
		if err != nil {
			publishingError(c, err)
			return
		}
		c.JSON(http.StatusOK, post)
		return
	} // Role2: 文章列表
	posts, err := h.editor.ListPosts(section)
	if err != nil {
		publishingError(c, err)
		return
	}
	c.JSON(http.StatusOK, posts)
}

// TODO
func (h *Handler) SavePost(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20) // 限制请求体最大为 4 MiB，防止超大请求消耗过多服务器内存
	var input publishing.PostInput
	if err := c.ShouldBindJSON(&input); err != nil {
		publishingBodyError(c, err)
		return
	}
	post, created, err := h.editor.SavePost(input) // 新建md文件(保存文章),用于后续存入milvus文档
	if err != nil {
		publishingError(c, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	ctx := c.Request.Context()
	hugo := h.buildSite(ctx, "") // 刷新 Hugo 静态页面
	sync := h.syncPosts(ctx)     // 主动开始同步milvus
	c.JSON(status, gin.H{"post": post, "hugo": hugo, "index": sync})
}

// DeletePost 删除文章文件，刷新静态站点并清理该文章的向量。
func (h *Handler) DeletePost(c *gin.Context) {
	path, deleted, err := h.editor.DeletePost(c.Query("section"), c.Query("slug"))
	if err != nil {
		publishingError(c, err)
		return
	}
	ctx := c.Request.Context()
	hugo := h.buildSite(ctx, path) // 构建静态网页
	sync := h.syncPosts(ctx)
	c.JSON(http.StatusOK, gin.H{"path": path, "deleted": deleted, "hugo": hugo, "index": sync})
}

// UploadImage 保存 multipart 的 file 图片并返回站内路径。
func (h *Handler) UploadImage(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, publishing.MaxImageBytes+(64<<10))
	file, _, err := c.Request.FormFile("file") // 对应前端的form.append("file",file) 用于存储图片
	if c.Request.MultipartForm != nil {
		defer c.Request.MultipartForm.RemoveAll() // 清理缓存
	}
	if err != nil {
		publishingBodyError(c, err)
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, publishing.MaxImageBytes+1)) // 读取图片资源(允许读取最大限制+1个字节(超过说明真爆了))
	if err != nil {
		publishingBodyError(c, err)
		return
	}
	if len(data) > publishing.MaxImageBytes {
		publishingBodyError(c, &http.MaxBytesError{Limit: publishing.MaxImageBytes})
		return
	}
	path, err := h.editor.SaveImage(data)
	if err != nil {
		publishingError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"path": path, "hugo": h.buildSite(c.Request.Context(), "")})
	// 前端会根据实际情况选择 文章封面和正文封面
}

type hugoStatus struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// Hugo构建
func (h *Handler) buildSite(parent context.Context, removedPath string) hugoStatus {
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	if err := h.editor.Build(ctx, removedPath); err != nil {
		return hugoStatus{Error: err.Error()}
	}
	return hugoStatus{OK: true}
}

type indexStatus struct {
	indexer.SyncResult
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// 同步Milvus
func (h *Handler) syncPosts(parent context.Context) indexStatus {
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	result, err := h.indexer.SyncAll(ctx, false) // 这里 false 对应 增量同步   true 对应强制重新索引所有文章。
	status := indexStatus{SyncResult: result, OK: err == nil && len(result.Errors) == 0}
	if err != nil {
		status.Error = err.Error()
	}
	return status
}

func publishingError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, publishing.ErrInvalidPost), errors.Is(err, publishing.ErrPostContent), errors.Is(err, publishing.ErrImage):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, fs.ErrNotExist):
		c.JSON(http.StatusNotFound, gin.H{"error": "文章不存在"})
	case errors.Is(err, publishing.ErrAmbiguous), errors.Is(err, publishing.ErrInvalidFile), errors.Is(err, publishing.ErrFrontMatter):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	default:
		log.Printf("[WARN] %s %s: %v", c.Request.Method, c.FullPath(), err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "无法访问站点文件"})
	}
}

func publishingBodyError(c *gin.Context, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "请求体超过大小限制"})
		return
	}
	c.JSON(http.StatusBadRequest, gin.H{"error": "无效的文章 JSON 或图片表单"})
}
