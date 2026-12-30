package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"my-blog-api/internal/config"
	"my-blog-api/internal/embed"
	"my-blog-api/internal/handler"
	"my-blog-api/internal/indexer"
	"my-blog-api/internal/llm"
	"my-blog-api/internal/milvus"
	"my-blog-api/internal/store"
)

func main() {
	cfg := config.Load()

	st, err := store.NewSQLiteStore(cfg.SQLitePath)
	if err != nil {
		log.Fatalf("[FATAL] 初始化 SQLite 失败: %v", err)
	}
	defer st.Close()

	embClient := embed.NewDoubaoClient(cfg.ArkAPIKey, cfg.ArkEmbedURL, cfg.ArkEmbedModel, cfg.ArkEmbedDim)
	mvClient := milvus.NewClient(cfg.MilvusURL, cfg.MilvusToken, cfg.MilvusCollection)
	dsClient := llm.NewDeepSeekClient(cfg.DeepSeekAPIKey, cfg.DeepSeekBaseURL, cfg.DeepSeekModel)
	idx := indexer.New(cfg.ContentDir, st, embClient, mvClient)

	if !embClient.Configured() {
		log.Printf("[WARN] 未检测到 ARK_API_KEY（请复制 .env.example 为 .env 并填入火山方舟 Key）")
	}
	if !dsClient.Configured() {
		log.Printf("[INFO] 配置 DEEPSEEK_API_KEY 后即可使用站内问答")
	}

	r := gin.Default()
	// 默认为直连模式，限制客户端通过转发头伪造限流和点赞使用的 IP。
	if err := r.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		log.Fatalf("[FATAL] TRUSTED_PROXIES 配置无效: %v", err)
	}
	r.Use(corsMiddleware(cfg.CORSOrigin))
	// 跨域中间件
	h := handler.New(cfg, st, embClient, mvClient, dsClient, idx)
	h.RegisterRoutes(r) // 注册路由

	// 监听信号 这里声明的ctx可以随时响应中断等信号
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		idx.Run(ctx)
	}()

	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           r,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       60 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done() // 等待中断信号
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			_ = server.Close()
		}
	}()

	log.Printf("[READY] Future Gadget Lab API 已启动 -> http://localhost:%s", cfg.Port)
	err = server.ListenAndServe() // 一直堵塞 直到监听到server.Shutdown()
	stop()
	<-shutdownDone
	<-workerDone
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("[FATAL] HTTP 服务退出: %v", err)
	}
}

// 跨域中间件
func corsMiddleware(allowOrigin string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", allowOrigin)
		c.Header("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type, X-Admin-Token")
		c.Header("Access-Control-Expose-Headers", "Retry-After")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}
