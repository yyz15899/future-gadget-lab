package indexer

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"my-blog-api/internal/embed"
	"my-blog-api/internal/milvus"
	"my-blog-api/internal/store"
)

type indexREST struct {
	vectors    map[int64]string
	failDelete bool
}

func (m *indexREST) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	reply := `{"code":0}`
	switch req.URL.Path {
	case "/v2/vectordb/collections/list":
	case "/v2/vectordb/collections/has":
		reply = `{"code":0,"data":{"has":true}}`
	case "/embed":
		reply = `{"data":{"embedding":[1,0]}}`
	case "/v2/vectordb/entities/upsert":
		var payload struct {
			Data []struct {
				ID   int64  `json:"id"`
				Text string `json:"text"`
			} `json:"data"`
		}
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			return nil, err
		}
		for _, doc := range payload.Data {
			m.vectors[doc.ID] = doc.Text
		}
	case "/v2/vectordb/entities/delete":
		if m.failDelete {
			reply = `{"code":1,"message":"temporary failure"}`
			break
		}
		var payload struct {
			Filter string `json:"filter"`
		}
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			return nil, err
		}
		var ids []int64
		if err := json.Unmarshal([]byte(strings.TrimPrefix(payload.Filter, "id in ")), &ids); err != nil {
			return nil, err
		}
		for _, id := range ids {
			delete(m.vectors, id)
		}
	default:
		return nil, fmt.Errorf("unexpected upstream path %s", req.URL.Path)
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
}

func useIndexREST(t *testing.T) *indexREST {
	t.Helper()
	mock := &indexREST{vectors: make(map[int64]string)}
	previous := http.DefaultTransport
	http.DefaultTransport = mock
	t.Cleanup(func() { http.DefaultTransport = previous })
	return mock
}

func openTestIndexer(t *testing.T, dbPath, root string) (*Indexer, *store.SQLiteStore) {
	t.Helper()
	db, err := store.NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	emb := embed.NewDoubaoClient("fixture-key", "https://fixture.invalid/embed", "fixture", 0)
	mv := milvus.NewClient("https://fixture.invalid", "", "posts")
	return New(root, db, emb, mv), db
}

func writeMarkdown(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyIndexMigrationAndPendingCleanup(t *testing.T) {
	mock := useIndexREST(t)
	const slug = "/hello/"
	const raw = "+++\ntitle = 'Hello'\n+++\n导语\n\n## 前段\n正文\n\n### 后段\n后文"
	root := t.TempDir()
	path := filepath.Join(root, "hello.md")
	writeMarkdown(t, path, raw)
	dbPath := filepath.Join(t.TempDir(), "legacy.db")

	legacy, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(raw))
	_, err = legacy.Exec(`
		CREATE TABLE index_state (slug TEXT PRIMARY KEY, title TEXT NOT NULL, content_hash TEXT NOT NULL, updated_at DATETIME);
		INSERT INTO index_state (slug, title, content_hash) VALUES (?, ?, ?)
	`, slug, "Hello", hex.EncodeToString(digest[:]))
	_ = legacy.Close()
	if err != nil {
		t.Fatal(err)
	}
	hasher := fnv.New64a()
	_, _ = io.WriteString(hasher, slug)
	legacyID := int64(hasher.Sum64() & 0x7fffffffffffffff)
	mock.vectors[legacyID] = "old document"

	idx, db := openTestIndexer(t, dbPath, root)
	res, err := idx.SyncAll(t.Context(), false)
	if err != nil || res.Indexed != 1 || len(res.Errors) != 0 || len(mock.vectors) != 3 || mock.vectors[legacyID] != "导语" {
		t.Fatalf("migration failed: %+v, %v, vectors=%v", res, err, mock.vectors)
	}
	res, err = idx.SyncAll(t.Context(), false)
	if err != nil || res.Skipped != 1 || len(res.Errors) != 0 {
		t.Fatalf("unchanged article was not skipped: %+v, %v", res, err)
	}

	writeMarkdown(t, path, "简短内容")
	mock.failDelete = true
	res, err = idx.SyncAll(t.Context(), false)
	states, stateErr := db.IndexStates(t.Context())
	if err != nil || stateErr != nil || len(res.Errors) != 1 || !states[slug].Pending || states[slug].ChunkCount != 3 {
		t.Fatalf("failed cleanup lost pending range: %+v, %v, states=%v, %v", res, err, states, stateErr)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	mock.failDelete = false
	res, err = idx.SyncAll(t.Context(), false)
	states, stateErr = db.IndexStates(t.Context())
	if err != nil || stateErr != nil || len(res.Errors) != 0 || len(states) != 0 || len(mock.vectors) != 0 {
		t.Fatalf("removed article left stale vectors: %+v, %v, states=%v, vectors=%v", res, err, states, mock.vectors)
	}
}

func TestMarkdownChunksRetainLateContentAndIgnoreFencedHeadings(t *testing.T) {
	raw := "---\ntitle: '实际标题'\ndraft: true # 草稿\n---\n## 开头\n\n~~~md\n## 代码块标题\n~~~\n\n" +
		strings.Repeat("字", 3200) + "后段标记\n\n### 子段\n结尾"
	doc, err := parseMarkdown(raw, "hello.md")
	if err != nil || !doc.Draft || doc.Title != "实际标题" {
		t.Fatalf("invalid front matter: %+v %v", doc, err)
	}
	chunks := chunkMarkdown(doc)
	if len(chunks) < 4 || !strings.Contains(chunks[len(chunks)-2].Text, "后段标记") || chunks[len(chunks)-1].Heading != "开头 / 子段" {
		t.Fatalf("lost late content or heading hierarchy")
	}
	for _, chunk := range chunks {
		if chunk.Heading == "代码块标题" || len([]rune(chunk.Text)) > 1500 {
			t.Fatalf("wrong chunk boundary: %q", chunk.Heading)
		}
	}
}

func TestWorkerIndexesNewSubdirectoryAndCleansRemovedArticle(t *testing.T) {
	useIndexREST(t)
	dir := t.TempDir()
	idx, db := openTestIndexer(t, filepath.Join(t.TempDir(), "worker.db"), dir)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		idx.Run(ctx)
	}()
	t.Cleanup(func() {
		stop()
		<-done
	})

	subdir := filepath.Join(dir, "nested")
	if err := os.Mkdir(subdir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(subdir, "hello.md")
	writeMarkdown(t, path, "## 第一段\n段落")
	const slug = "/nested/hello/"
	waitForHash := func(expected string) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			states, err := db.IndexStates(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if state := states[slug]; !state.Pending && state.Hash == expected {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("worker did not reach expected state for %s", slug)
	}
	waitForHash(chunkedHash([]byte("## 第一段\n段落")))
	writeMarkdown(t, path, "## 改写\n段落")
	waitForHash(chunkedHash([]byte("## 改写\n段落")))
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	waitForHash("")
}
