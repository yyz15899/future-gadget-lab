package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type DoubaoClient struct {
	apiKey     string
	endpoint   string // 请求地址
	model      string
	dimensions int // 向量维度
	httpClient *http.Client
}

func NewDoubaoClient(apiKey, endpoint, model string, dimensions int) *DoubaoClient {
	return &DoubaoClient{
		apiKey:     strings.TrimSpace(apiKey),
		endpoint:   strings.TrimSpace(endpoint),
		model:      strings.TrimSpace(model),
		dimensions: dimensions, // 向量维度
		httpClient: &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *DoubaoClient) Configured() bool {
	return c.apiKey != "" && c.apiKey != "你的火山方舟API_Key"
}

// EmbedText 调用火山方舟 doubao-embedding-vision 多模态向量接口（支持后续扩展图片）
func (c *DoubaoClient) EmbedText(ctx context.Context, text string) ([]float32, error) {
	if !c.Configured() {
		return nil, errors.New("未配置 ARK_API_KEY，请在 server/.env 中填入你的火山方舟 API Key")
	}

	payload := map[string]any{
		"model": c.model,
		"input": []map[string]any{
			{"type": "text", "text": text},
		},
	}
	if c.dimensions > 0 {
		payload["dimensions"] = c.dimensions
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("调用豆包向量接口失败: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("豆包向量接口返回 HTTP %d: %s", resp.StatusCode, string(raw))
	}

	// 兼容火山方舟 multimodal 的两种返回格式：data.embedding 或 data[0].embedding
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("解析豆包响应失败: %w", err)
	}

	var single struct {
		Embedding []float32 `json:"embedding"`
	}
	if err := json.Unmarshal(envelope.Data, &single); err == nil && len(single.Embedding) > 0 {
		return single.Embedding, nil
	}

	var list []struct {
		Embedding []float32 `json:"embedding"`
	}
	if err := json.Unmarshal(envelope.Data, &list); err == nil && len(list) > 0 && len(list[0].Embedding) > 0 {
		return list[0].Embedding, nil
	}

	return nil, fmt.Errorf("豆包响应中未找到 embedding 字段: %s", string(raw))
}
