package handler

import (
	"crypto/subtle"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// 管理员权限
func (h *Handler) requireAdmin(c *gin.Context) {
	token := h.cfg.AdminToken
	if token == "" || token == "el-psy-kongroo" ||
		subtle.ConstantTimeCompare([]byte(c.GetHeader("X-Admin-Token")), []byte(token)) != 1 {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "无效的 X-Admin-Token"})
		return
	}
	c.Next()
}

// 请求体大小限制
func limitJSONBody(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	c.Next()
}

// limitPerIP 为每个 IP 维护一分钟窗口，请求到达时清理过期记录。
func limitPerIP(requests int) gin.HandlerFunc {
	const maxIPs = 4096
	type window struct {
		count int
		end   time.Time
	}
	windows := make(map[string]window)
	var mu sync.Mutex
	var sweepAt time.Time

	return func(c *gin.Context) {
		ip := c.ClientIP()
		now := time.Now()
		mu.Lock()
		if !now.Before(sweepAt) {
			for key, entry := range windows {
				if !now.Before(entry.end) {
					delete(windows, key)
				}
			}
			sweepAt = now.Add(time.Minute)
		}
		entry, known := windows[ip]
		if !now.Before(entry.end) {
			entry = window{end: now.Add(time.Minute)}
		}
		if entry.count >= requests || (!known && len(windows) >= maxIPs) {
			retryAt := entry.end
			if !known {
				retryAt = sweepAt
			}
			mu.Unlock()
			retryAfter := (retryAt.Sub(now) + time.Second - 1) / time.Second
			c.Header("Retry-After", strconv.FormatInt(int64(retryAfter), 10))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "请求过于频繁，请稍后再试"})
			return
		}
		entry.count++
		windows[ip] = entry
		mu.Unlock()
		c.Next()
	}
}
