package milvus

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	baseURL    string
	token      string
	collection string
	httpClient *http.Client
}

// 分块数据
type DocEntity struct {
	Slug    string
	Title   string
	Snippet string
	Text    string
	Vector  []float32
}

type SearchHit struct {
	Slug    string  `json:"slug"`
	Title   string  `json:"title"`
	Snippet string  `json:"snippet"`
	Score   float64 `json:"score"`
	Text    string  `json:"-"`
}

// milvus客户端
func NewClient(baseURL, token, collection string) *Client {
	return &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		token:      strings.TrimSpace(token),
		collection: collection,
		httpClient: &http.Client{Timeout: 8 * time.Second},
	}
}

// Ping 检测 Milvus REST v2 接口是否连通
func (c *Client) Ping(ctx context.Context) error {
	_, err := c.post(ctx, "/v2/vectordb/collections/list", map[string]any{})
	if err != nil {
		return fmt.Errorf("无法连接 Milvus (%s)，请确认 Docker 中已启动其中一个 milvus-1 容器: %w", c.baseURL, err)
	}
	return nil
}

// 检查整张表(lab_blog_posts)是否存在于milvus中
func (c *Client) HasCollection(ctx context.Context) (bool, error) {
	raw, err := c.post(ctx, "/v2/vectordb/collections/has", map[string]any{
		"collectionName": c.collection,
	}) // 查存(map是否存在)
	if err != nil {
		return false, err
	}
	var hasResp struct {
		Data struct {
			Has *bool `json:"has"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &hasResp); err != nil {
		return false, err
	}
	if hasResp.Data.Has == nil {
		return false, fmt.Errorf("Milvus 集合检查缺少 data.has")
	}
	return *hasResp.Data.Has, nil
}

// CreateCollection 使用实际向量维度创建 COSINE 集合。
func (c *Client) CreateCollection(ctx context.Context, dim int) error {
	_, err := c.post(ctx, "/v2/vectordb/collections/create", map[string]any{
		"collectionName":   c.collection,
		"dimension":        dim,
		"metricType":       "COSINE",
		"primaryFieldName": "id",
		"vectorFieldName":  "vector",
		"params":           map[string]bool{"enableDynamicField": true},
	})
	return err
}

// UpsertChunks 按分块序号写入稳定主键，允许对同一文章安全重试。
func (c *Client) UpsertChunks(ctx context.Context, docs []DocEntity) error {
	const batchSize = 16
	for start := 0; start < len(docs); start += batchSize {
		end := min(start+batchSize, len(docs))
		data := make([]map[string]any, 0, end-start)
		for i := start; i < end; i++ {
			doc := docs[i]
			data = append(data, map[string]any{
				"id":      chunkID(doc.Slug, i), // 文章的每个分块区分标识
				"vector":  doc.Vector,
				"slug":    doc.Slug,
				"title":   doc.Title,
				"snippet": doc.Snippet,
				"text":    doc.Text,
			})
		}
		if _, err := c.post(ctx, "/v2/vectordb/entities/upsert", map[string]any{
			"collectionName": c.collection,
			"data":           data,
		}); err != nil {
			return err
		}
	}
	return nil
}

// DeleteChunks 删除 [start, end) 范围内的主键，支持旧版单向量文章。
func (c *Client) DeleteChunks(ctx context.Context, slug string, start, end int) error {
	const batchSize = 128
	for start < end {
		stop := min(start+batchSize, end)
		ids := make([]string, 0, stop-start)
		for i := start; i < stop; i++ {
			ids = append(ids, strconv.FormatInt(chunkID(slug, i), 10))
		}
		if _, err := c.post(ctx, "/v2/vectordb/entities/delete", map[string]any{
			"collectionName": c.collection,
			"filter":         "id in [" + strings.Join(ids, ",") + "]",
		}); err != nil {
			return err
		}
		start = stop
	}
	return nil
}

// Search 返回每个 slug 的最高分分块。
func (c *Client) Search(ctx context.Context, vec []float32, topK int) ([]SearchHit, error) {
	if topK <= 0 || topK > 20 {
		topK = 5
	}
	return c.searchBySlug(ctx, vec, topK, "")
}

// Related 使用文章首块的现有向量召回其他文章(推荐页)。
func (c *Client) Related(ctx context.Context, slug string, limit int) ([]SearchHit, error) {
	exists, err := c.HasCollection(ctx)
	if err != nil {
		return nil, err
	}
	if !exists {
		return []SearchHit{}, nil
	}
	raw, err := c.post(ctx, "/v2/vectordb/entities/get", map[string]any{
		"collectionName": c.collection,
		"id":             []int64{chunkID(slug, 0)},
		"outputFields":   []string{"slug", "vector"},
	})
	if err != nil {
		return nil, err
	}

	var resp struct {
		Data []struct {
			Slug   string    `json:"slug"`
			Vector []float32 `json:"vector"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("解析 Milvus 文章向量失败: %w", err)
	}
	if len(resp.Data) == 0 || resp.Data[0].Slug != slug {
		return []SearchHit{}, nil
	}
	if len(resp.Data[0].Vector) == 0 {
		return nil, fmt.Errorf("Milvus 文章向量为空")
	}
	return c.searchBySlug(ctx, resp.Data[0].Vector, limit, slug)
}

// 搜索相关文档 同时排除检索到的post本身
func (c *Client) searchBySlug(ctx context.Context, vec []float32, limit int, excludeSlug string) ([]SearchHit, error) {
	hits := make([]SearchHit, 0, limit)    // 本次展示的相关帖子
	seen := make(map[string]bool, limit+1) //
	var excluded []string
	if excludeSlug != "" { // 排除非相关文章(一般就是排除当前文章)
		seen[excludeSlug] = true
		excluded = append(excluded, excludeSlug)
	}
	candidateLimit := limit * 4
	for len(hits) < limit {
		payload := map[string]any{
			"collectionName": c.collection,
			"data":           [][]float32{vec},
			"annsField":      "vector",
			"limit":          candidateLimit,
			"outputFields":   []string{"slug", "title", "snippet", "text"},
			// 额外返回的字段
		}
		if len(excluded) > 0 {
			// JSON 字符串转义可安全保留 slug 中的引号及反斜线。
			quoted, err := json.Marshal(excluded)
			if err != nil {
				return nil, err
			}
			payload["filter"] = "slug not in " + string(quoted)
		}
		// 发送检索请求(原生http直接向milvus服务器发请求)
		raw, err := c.post(ctx, "/v2/vectordb/entities/search", payload)
		if err != nil {
			return nil, err
		}
		//
		var resp struct {
			Data []struct {
				Slug    string  `json:"slug"`    // 短标题
				Title   string  `json:"title"`   // 标题
				Snippet string  `json:"snippet"` // 摘要
				Score   float64 `json:"distance"`
				Text    string  `json:"text"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, fmt.Errorf("解析 Milvus 检索结果失败: %w", err)
		}
		before := len(hits)
		// COSINE 结果按分数降序返回，首个命中即该文章的最高分分块。
		for _, item := range resp.Data {
			//	score定义展示标准
			if item.Slug == "" || seen[item.Slug] || item.Score <= 0.4 {
				// Slug为空     Slug已经存在     Score<= 0.4
				continue
			}
			hits = append(hits, SearchHit(item))
			seen[item.Slug] = true
			excluded = append(excluded, item.Slug)
			if len(hits) == limit {
				return hits, nil
			}
		}
		// 一个文章占满候选时，排除已返回的 slug 再找下一批。
		if len(resp.Data) < candidateLimit || len(hits) == before {
			break
		}
	}
	return hits, nil
}

// 自封装post()
func (c *Client) post(ctx context.Context, path string, payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Milvus HTTP %d: %s", resp.StatusCode, string(raw))
	}

	var status struct {
		Code    *int   `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &status); err != nil {
		return nil, fmt.Errorf("解析 Milvus 响应失败: %w", err)
	}
	if status.Code == nil {
		return nil, fmt.Errorf("Milvus 响应缺少 code 字段")
	}
	if *status.Code != 0 {
		return nil, fmt.Errorf("Milvus error %d: %s", *status.Code, status.Message)
	}
	return raw, nil
}

// 定义分块序号
func chunkID(slug string, index int) int64 {
	if index == 0 {
		return slugToID(slug)
	}
	return slugToID(slug + "\x00" + strconv.Itoa(index))
}

// slugToID 将文章路径映射为稳定正数 int64 主键，确保重复 Upsert 精准覆盖
func slugToID(slug string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(slug))
	return int64(h.Sum64() & 0x7fffffffffffffff)
}
