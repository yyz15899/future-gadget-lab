package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"my-blog-api/internal/llm"
	"my-blog-api/internal/milvus"
)

type chatRequest struct {
	Question string `json:"question"`
	TopK     int    `json:"top_k"`
}

// Chat 返回一条完整的 RAG 回答和来源文章。
func (h *Handler) Chat(c *gin.Context) {
	req, ok := h.bindChatRequest(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	sources, knowledge := h.chatKnowledge(ctx, req)
	answer, err := h.llm.AskWithContext(ctx, req.Question, knowledge)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"answer": answer, "sources": sources})
}

// ChatStream 用 SSE 依次发送来源、回答增量和结束事件。
func (h *Handler) ChatStream(c *gin.Context) {
	req, ok := h.bindChatRequest(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	sources, knowledge := h.chatKnowledge(ctx, req)
	if sources == nil {
		sources = []milvus.SearchHit{}
	}
	stream, err := h.llm.OpenStream(ctx, req.Question, knowledge)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	defer stream.Close()

	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache, no-transform")
	c.Header("X-Accel-Buffering", "no")
	if err := writeSSE(c, "sources", gin.H{"sources": sources}); err != nil {
		return
	}

	err = llm.ReadDeltas(stream, func(delta string) error {
		if delta == "" {
			if _, err := c.Writer.WriteString(": keep-alive\n\n"); err != nil {
				return err
			}
			c.Writer.Flush()
			return nil
		}
		return writeSSE(c, "delta", gin.H{"delta": delta})
	})
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		log.Printf("[WARN] DeepSeek 流式问答中断: %v", err)
		_ = writeSSE(c, "error", gin.H{"error": "DeepSeek 流式响应中断"})
		return
	}
	_ = writeSSE(c, "done", gin.H{"done": true})
}

func (h *Handler) bindChatRequest(c *gin.Context) (chatRequest, bool) {
	var req chatRequest
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Question) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入问题"})
		return req, false
	}
	if !h.llm.Configured() {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "尚未配置 DEEPSEEK_API_KEY，请在 server/.env 中填入 DeepSeek 官方 API Key"})
		return req, false
	}
	return req, true
}

// TODO 追溯milvus数据检索 handler.search
func (h *Handler) chatKnowledge(ctx context.Context, req chatRequest) ([]milvus.SearchHit, string) {
	const empty = "（当前未检索到匹配的站内知识库片段）"
	if !h.embedder.Configured() || h.milvus.Ping(ctx) != nil {
		return nil, empty
	}
	vec, err := h.embedder.EmbedText(ctx, req.Question)
	if err != nil {
		return nil, empty
	}
	sources, err := h.milvus.Search(ctx, vec, req.TopK)
	if err != nil {
		return nil, empty
	}
	if len(sources) == 0 {
		return sources, empty
	}

	var knowledge strings.Builder
	for i, hit := range sources {
		text := hit.Text
		if text == "" {
			text = hit.Snippet
		}
		fmt.Fprintf(&knowledge, "[%d] 《%s》(%s): %s\n", i+1, hit.Title, hit.Slug, text)
	}
	return sources, knowledge.String()
}

func writeSSE(c *gin.Context, event string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, data); err != nil {
		return err
	}
	c.Writer.Flush()
	return nil
}
