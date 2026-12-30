package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"my-blog-api/internal/config"
	"my-blog-api/internal/embed"
	"my-blog-api/internal/indexer"
	"my-blog-api/internal/llm"
	"my-blog-api/internal/milvus"
	"my-blog-api/internal/store"
)

type mockTransport func(*http.Request) (*http.Response, error)

func (f mockTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newTestAPI(t *testing.T, token string, transport mockTransport) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	previous := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = previous })

	db, err := store.NewSQLiteStore(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	emb := embed.NewDoubaoClient("fixture-key", "https://fixture.invalid/embed", "fixture", 0)
	mv := milvus.NewClient("https://fixture.invalid", "", "posts")
	ds := llm.NewDeepSeekClient("fixture-key", "https://fixture.invalid", "fixture")
	dir := t.TempDir()
	site := t.TempDir()
	cfg := config.Config{AdminToken: token, ContentDir: dir, HugoRoot: site, HugoBin: filepath.Join(site, "missing-hugo")}
	h := New(cfg, db, emb, mv, ds, indexer.New(dir, db, emb, mv))
	engine := gin.New()
	if err := engine.SetTrustedProxies(nil); err != nil {
		t.Fatal(err)
	}
	h.RegisterRoutes(engine)
	return engine
}

func fakeAPI(r *http.Request) (*http.Response, error) {
	var reply string
	switch r.URL.Path {
	case "/embed":
		reply = `{"data":{"embedding":[1,0]}}`
	case "/v2/vectordb/collections/list":
		reply = `{"code":0,"data":["posts"]}`
	case "/v2/vectordb/collections/has":
		reply = `{"code":0,"data":{"has":true}}`
	case "/v2/vectordb/entities/upsert", "/v2/vectordb/entities/delete":
		reply = `{"code":0}`
	case "/v2/vectordb/entities/get":
		reply = `{"code":0,"data":[{"slug":"/tech/hello/","vector":[1,0]}]}`
	case "/v2/vectordb/entities/search":
		reply = `{"code":0,"data":[
			{"slug":"/tech/hello/","title":"Hello","snippet":"best","text":"full chunk","distance":0.9},
			{"slug":"/tech/hello/","title":"Hello","snippet":"duplicate","distance":0.8},
			{"slug":"/tech/other/","title":"Other","snippet":"legacy","distance":0.7}]}`
	case "/chat/completions":
		reply = `{"choices":[{"message":{"content":"答案"}}]}`
	default:
		return nil, fmt.Errorf("unexpected upstream path %s", r.URL.Path)
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
}

func serve(t *testing.T, api *gin.Engine, method, path, body, token string, status int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-Admin-Token", token)
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	if rec.Code != status {
		t.Fatalf("%s %s got %d, want %d: %s", method, path, rec.Code, status, rec.Body.String())
	}
	return rec
}

func TestLegacyRouteJSON(t *testing.T) {
	const token = "test-admin-token"
	api := newTestAPI(t, token, fakeAPI)
	for _, tc := range []struct {
		method, path, body string
		want               string
	}{
		{"GET", "/api/health", "", `{"status":"ok","worldline":"1.048596","sqlite":"ok","milvus":"ok","milvus_error":"","doubao_embed_ready":true,"deepseek_chat_ready":true}`},
		{"GET", "/api/stats", "", `{"total_posts":0,"total_views":0,"total_likes":0,"divergence":"1.048596"}`},
		{"GET", "/api/posts/meta?slug=tech/hello", "", `{"slug":"/tech/hello/","views":0,"likes":0,"liked":false}`},
		{"POST", "/api/posts/view", `{"slug":"tech/hello","title":"Hello"}`, `{"slug":"/tech/hello/","views":1}`},
		{"POST", "/api/posts/like", `{"slug":"/tech/hello/","title":"Hello"}`, `{"slug":"/tech/hello/","title":"Hello","views":1,"likes":1,"liked":true}`},
		{"GET", "/api/posts/top?limit=5", "", `[{"slug":"/tech/hello/","title":"Hello","views":1,"likes":1,"liked":false}]`},
		{"POST", "/api/search", `{"query":"hello","top_k":2}`, `[
			{"slug":"/tech/hello/","title":"Hello","snippet":"best","score":0.9},
			{"slug":"/tech/other/","title":"Other","snippet":"legacy","score":0.7}]`},
		{"POST", "/api/chat", `{"question":"hello","top_k":1}`, `{"answer":"答案","sources":[
			{"slug":"/tech/hello/","title":"Hello","snippet":"best","score":0.9}]}`},
		{"POST", "/api/admin/reindex?force=true", "", `{"indexed":0,"skipped":0}`},
		{"GET", "/api/posts/related?slug=tech/hello&limit=1", "", `[
			{"slug":"/tech/other/","title":"Other","snippet":"legacy","score":0.7}]`},
	} {
		rec := serve(t, api, tc.method, tc.path, tc.body, token, http.StatusOK)
		var actual, expected any
		if err := json.Unmarshal(rec.Body.Bytes(), &actual); err != nil {
			t.Fatalf("%s invalid response: %v", tc.path, err)
		}
		if err := json.Unmarshal([]byte(tc.want), &expected); err != nil {
			t.Fatal(err)
		}
		actualJSON, _ := json.Marshal(actual)
		expectedJSON, _ := json.Marshal(expected)
		if string(actualJSON) != string(expectedJSON) {
			t.Fatalf("%s got %s, want %s", tc.path, actualJSON, expectedJSON)
		}
	}
}

func TestCommunityAndSharedChatLimit(t *testing.T) {
	const token = "test-admin-token"
	api := newTestAPI(t, token, fakeAPI)
	serve(t, api, "POST", "/api/comments", `{"slug":"tech/hello","author":"访客","content":"评论"}`, "", 201)
	rec := serve(t, api, "GET", "/api/comments?slug=tech/hello", "", "", 200)
	if !strings.Contains(rec.Body.String(), `"content":"评论"`) {
		t.Fatal(rec.Body.String())
	}
	serve(t, api, "DELETE", "/api/admin/comments/1", "", "", 401)
	serve(t, api, "DELETE", "/api/admin/comments/1", "", token, 204)
	serve(t, api, "DELETE", "/api/admin/comments/1", "", token, 404)
	serve(t, api, "POST", "/api/admin/moments", `{"content":"动态"}`, token, 201)
	rec = serve(t, api, "GET", "/api/moments", "", "", 200)
	if !strings.Contains(rec.Body.String(), `"content":"动态"`) {
		t.Fatal(rec.Body.String())
	}
	serve(t, api, "DELETE", "/api/admin/moments?id=1", "", token, 204)

	for range 10 {
		serve(t, api, "POST", "/api/chat", `{}`, "", 400)
	}
	req := httptest.NewRequest("POST", "/api/chat/stream", strings.NewReader(`{}`))
	req.Header.Set("X-Forwarded-For", "192.0.2.42")
	rec = httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	if rec.Code != 429 || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("stream request bypassed shared quota: %d %s", rec.Code, rec.Body.String())
	}
}

type flushRecorder struct {
	*httptest.ResponseRecorder
	flushed chan string
}

func (w flushRecorder) Flush() {
	w.ResponseRecorder.Flush()
	w.flushed <- w.Body.String()
}

func TestChatStreamFlushesBeforeUpstreamFinishes(t *testing.T) {
	upstream, writer := io.Pipe()
	api := newTestAPI(t, "test-admin-token", func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/chat/completions" {
			return fakeAPI(r)
		}
		var req struct {
			Stream bool `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !req.Stream {
			return nil, fmt.Errorf("expected a DeepSeek stream request")
		}
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Content-Type": {"text/event-stream"}},
			Body:       upstream,
		}, nil
	})
	rec := flushRecorder{httptest.NewRecorder(), make(chan string, 8)}
	req := httptest.NewRequest("POST", "/api/chat/stream", strings.NewReader(`{"question":"hello","top_k":1}`))
	ctx, cancel := context.WithTimeout(req.Context(), 5*time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		api.ServeHTTP(rec, req.WithContext(ctx))
	}()
	t.Cleanup(func() {
		cancel()
		_ = writer.Close()
		<-done
	})
	awaitFlush := func(want string) {
		t.Helper()
		select {
		case frame := <-rec.flushed:
			if !strings.Contains(frame, want) {
				t.Fatalf("expected %q in %q", want, frame)
			}
		case <-ctx.Done():
			t.Fatal("SSE frame was not flushed")
		}
	}
	awaitFlush("event: sources\ndata: {\"sources\":[{\"slug\":\"/tech/hello/\"")
	if _, err := io.WriteString(writer, "data: {\"choices\":[{\"delta\":{\"content\":\"你 好\"}}]}\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	awaitFlush("event: delta\ndata: {\"delta\":\"你 好\"}")
	if _, err := io.WriteString(writer, "data: [DONE]\n\n"); err != nil {
		t.Fatal(err)
	}
	awaitFlush("event: done\ndata: {\"done\":true}")
}

func TestAdminPublishingRoutes(t *testing.T) {
	const token = "test-admin-token"
	var upserted, deleted bool
	api := newTestAPI(t, token, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/v2/vectordb/entities/upsert":
			upserted = true
		case "/v2/vectordb/entities/delete":
			deleted = true
		}
		return fakeAPI(req)
	})

	const body = `{"section":"tech","slug":"editor-test","title":"测试文章","description":"摘要","tags":["Go"],"content":"## 正文"}`
	serve(t, api, "POST", "/api/admin/posts", body, "", 401)
	serve(t, api, "POST", "/api/admin/posts", `{"section":"../tech","slug":"bad","title":"bad","content":"bad"}`, token, 400)
	rec := serve(t, api, "POST", "/api/admin/posts", body, token, 201)
	if !upserted || !strings.Contains(rec.Body.String(), `"hugo":{"ok":false`) ||
		!strings.Contains(rec.Body.String(), `"index":{"indexed":1,"skipped":0,"ok":true}`) {
		t.Fatal(rec.Body.String())
	}
	serve(t, api, "POST", "/api/admin/posts", body, token, 200)
	rec = serve(t, api, "GET", "/api/admin/posts?section=tech", "", token, 200)
	if !strings.Contains(rec.Body.String(), `"slug":"editor-test"`) {
		t.Fatal(rec.Body.String())
	}
	rec = serve(t, api, "GET", "/api/admin/posts?slug=/tech/editor-test/", "", token, 200)
	if !strings.Contains(rec.Body.String(), `"content":"## 正文"`) || !strings.Contains(rec.Body.String(), `"raw":"+++`) {
		t.Fatal(rec.Body.String())
	}
	serve(t, api, "DELETE", "/api/admin/posts?slug=editor-test", "", token, 200)
	serve(t, api, "GET", "/api/admin/posts?slug=/tech/editor-test/", "", token, 404)
	if !deleted {
		t.Fatal("post deletion did not remove Milvus chunks")
	}

	var bodyBuffer bytes.Buffer
	form := multipart.NewWriter(&bodyBuffer)
	file, err := form.CreateFormFile("file", "../../ignored.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/admin/upload", &bodyBuffer)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("X-Admin-Token", token)
	rec = httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	if rec.Code != 201 || !strings.Contains(rec.Body.String(), `"path":"/images/uploads/`) ||
		strings.Contains(rec.Body.String(), "ignored.png") {
		t.Fatalf("unexpected upload response: %d %s", rec.Code, rec.Body.String())
	}
}
