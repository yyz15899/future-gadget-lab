package indexer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"

	"my-blog-api/internal/embed"
	"my-blog-api/internal/milvus"
	"my-blog-api/internal/store"
)

// 一次同步任务的执行报告
type SyncResult struct {
	Indexed int      `json:"indexed"` // 成功建立或更新索引的文章数量
	Skipped int      `json:"skipped"` // 跳过的文章数量
	Errors  []string `json:"errors,omitempty"`
}

type Indexer struct {
	contentDir string              // Markdown 文章源文件根目录
	store      *store.SQLiteStore  // SQLite，管理文章索引同步状态
	embedder   *embed.DoubaoClient // 豆包客户端，负责文本向量化
	milvus     *milvus.Client      // Milvus 客户端，负责向量数据管理
	syncing    chan struct{}       // 同步互斥控制，防止并发执行同步任务
}

func New(contentDir string, st *store.SQLiteStore, emb *embed.DoubaoClient, mv *milvus.Client) *Indexer {
	return &Indexer{
		contentDir: contentDir,
		store:      st,
		embedder:   emb,
		milvus:     mv,
		syncing:    make(chan struct{}, 1), // 防止并发写入
	}
}

// SyncAll 同步发布文章的向量分块，并清理已删除或转为草稿的文章。
func (idx *Indexer) SyncAll(ctx context.Context, force bool) (SyncResult, error) {
	// 后台监听和手动重建共用一次同步，等待中的请求可以取消。
	select {
	case idx.syncing <- struct{}{}:
		defer func() { <-idx.syncing }()
	case <-ctx.Done():
		return SyncResult{}, ctx.Err()
	}
	if err := idx.milvus.Ping(ctx); err != nil {
		log.Printf("milvus超时:%v", err)
		return SyncResult{}, err
	}
	// 检查Collection表是否存在
	collectionExists, err := idx.milvus.HasCollection(ctx)
	if err != nil {
		log.Printf("未在Milvus中找到相关文档")
		return SyncResult{}, err
	}
	// 判断是否需要强制重新检索所有文档数据到milvus
	force = force || !collectionExists
	states, err := idx.store.IndexStates(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	// 校验文章根目录是否存在且为目录
	root, err := os.Lstat(idx.contentDir) // 拿到目录
	if err != nil {
		return SyncResult{}, err
	}
	if !root.IsDir() {
		return SyncResult{}, fmt.Errorf("文章目录不可扫描: %s", idx.contentDir)
	}

	var res SyncResult
	// 遍历递归目录下的所有文件,子目录
	err = filepath.WalkDir(idx.contentDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// 是否为普通文件		||   文件名是否以md结尾
		if !d.Type().IsRegular() || !strings.EqualFold(filepath.Ext(d.Name()), ".md") {
			return nil
		}
		lowerName := strings.ToLower(d.Name())
		if lowerName == "_index.md" || lowerName == "collections.md" {
			return nil
		}
		// path为当前遍历到的子目录或文件
		//	"D:/blog/content/tech/mysql.md   转换为    tech/mysql.md
		slug := pathToSlug(idx.contentDir, path)
		rawBytes, err := os.ReadFile(path) // 读取当前路径的文件完整内容(不会是目录,详见IsRegural())
		if err != nil {
			delete(states, slug)
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", path, err))
			return nil
		}
		// 解析md中的元数据
		doc, err := parseMarkdown(string(rawBytes), path)
		if err != nil {
			delete(states, slug) // 没有成功解析出来meta时 直接删除sqlite数据 防止下次重新同步到milvus
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", slug, err))
			return nil
		}
		//
		if doc.Draft {
			res.Skipped++
			return nil
		}

		state := states[slug]
		delete(states, slug)
		hash := chunkedHash(rawBytes)                       // 通过hash值计算得出文章是否更改
		if !force && !state.Pending && state.Hash == hash { // 该md不需要重新同步
			res.Skipped++
			return nil
		}
		//
		if err := idx.syncArticle(ctx, slug, doc, hash, state.ChunkCount, &collectionExists); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", slug, err))
			return nil
		}

		res.Indexed++
		return nil
	})
	// 注意上面的回调函数如果return nil 会推出本次遍历,继续下一次
	if err != nil {
		return res, err
	}

	// 仅在完整扫描后清理，目录访问失败时保留已有索引状态。
	for slug, state := range states {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if collectionExists {
			if err := idx.store.MarkIndexPending(ctx, slug, state.ChunkCount); err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s 记录待清理状态失败: %v", slug, err))
				continue
			}
			if err := idx.milvus.DeleteChunks(ctx, slug, 0, state.ChunkCount); err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s 清理 Milvus 失败: %v", slug, err))
				continue
			}
		}
		if err := idx.store.DeleteIndexState(ctx, slug); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s 清理索引状态失败: %v", slug, err))
		}
	}
	return res, ctx.Err()
}

func (idx *Indexer) syncArticle(ctx context.Context, slug string, doc mdDoc, hash string, oldCount int, collectionExists *bool) error {
	sections := chunkMarkdown(doc)
	docs := make([]milvus.DocEntity, 0, len(sections))
	for _, section := range sections { // 遍历每个md的分块(selection)
		input := strings.Join([]string{
			truncateRunes(doc.Title, 120),
			truncateRunes(doc.Description, 140),
			truncateRunes(section.Heading, 120),
			section.Text,
		}, "\n")
		vector, err := idx.embedder.EmbedText(ctx, strings.TrimSpace(input))
		if err != nil {
			return fmt.Errorf("向量化失败: %w", err)
		}
		docs = append(docs, milvus.DocEntity{
			Slug: slug, Title: doc.Title, Vector: vector, Text: section.Text,
			Snippet: truncateRunes(strings.Join(strings.Fields(section.Text), " "), 120),
		})
	}
	// Milvus表不存在
	if !*collectionExists {
		// 后续进行全量同步
		if err := idx.milvus.CreateCollection(ctx, len(docs[0].Vector)); err != nil {
			return fmt.Errorf("创建 Milvus 集合失败: %w", err)
		}
		*collectionExists = true
	}
	//	将该slug记录为待同步
	if err := idx.store.MarkIndexPending(ctx, slug, max(oldCount, len(docs))); err != nil {
		return fmt.Errorf("记录待同步状态失败: %w", err)
	}
	// 开始执行同步逻辑
	if err := idx.milvus.UpsertChunks(ctx, docs); err != nil {
		return fmt.Errorf("写入 Milvus 失败: %w", err)
	}
	if err := idx.milvus.DeleteChunks(ctx, slug, len(docs), oldCount); err != nil {
		return fmt.Errorf("清理多余分块失败: %w", err)
	}
	return idx.store.SaveIndexState(ctx, slug, doc.Title, hash, len(docs))
}

// 检查哈希值()
func chunkedHash(raw []byte) string {
	h := sha256.New() // 创建一个hash计算器
	_, _ = h.Write([]byte("markdown-chunks-v1\x00"))
	_, _ = h.Write(raw)
	return hex.EncodeToString(h.Sum(nil))
}

// 生成文章slug ()
func pathToSlug(contentDir, filePath string) string {
	rel, err := filepath.Rel(contentDir, filePath) // 计算相对路径
	if err != nil {
		rel = filePath
	}
	rel = filepath.ToSlash(rel)
	rel = strings.TrimSuffix(rel, ".md")
	rel = strings.TrimSuffix(rel, "/index")
	rel = strings.Trim(rel, "/")
	return "/" + rel + "/"
}
