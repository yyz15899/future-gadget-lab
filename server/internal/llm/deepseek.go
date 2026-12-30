package llm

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

type DeepSeekClient struct {
	apiKey       string
	baseURL      string
	model        string
	httpClient   *http.Client // 普通请求
	streamClient *http.Client // 流式请求的HTTP客户端
	legacyChat   bool
}

func NewDeepSeekClient(apiKey, baseURL, model string) *DeepSeekClient {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	model = strings.TrimSpace(model)
	legacyChat := model == "deepseek-chat" &&
		(baseURL == "https://api.deepseek.com" || baseURL == "https://api.deepseek.com/v1")
	if legacyChat {
		model = "deepseek-flash"
	}
	return &DeepSeekClient{
		apiKey:       strings.TrimSpace(apiKey),
		baseURL:      baseURL,
		model:        model,
		httpClient:   &http.Client{Timeout: 45 * time.Second},
		streamClient: &http.Client{Timeout: 2 * time.Minute},
		legacyChat:   legacyChat,
	}
}

func (c *DeepSeekClient) Configured() bool {
	return c.apiKey != ""
}

// AskWithContext 返回结合知识库上下文生成的完整回答。
func (c *DeepSeekClient) AskWithContext(ctx context.Context, question, knowledgeContext string) (string, error) {
	resp, err := c.postChat(ctx, question, knowledgeContext, false)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if len(out.Choices) == 0 {
		return "", errors.New("DeepSeek 返回空结果")
	}
	return strings.TrimSpace(out.Choices[0].Message.Content), nil
}

// 检索知识库 回答问题
func (c *DeepSeekClient) postChat(ctx context.Context, question, knowledgeContext string, stream bool) (*http.Response, error) {
	if !c.Configured() {
		return nil, errors.New("未配置 DEEPSEEK_API_KEY，请在 server/.env 中填入 DeepSeek 官方 API Key")
	}

	systemPrompt := "你是未来道具研究所 Lab Member 004 牧濑红莉栖。请用干练、略带一点傲娇但非常专业清晰的语气，优先根据提供的站内知识库片段回答访客的问题；如果片段中没有相关信息，就坦诚说明并给出简洁解答。"
	userPrompt := fmt.Sprintf("【站内知识库检索片段】\n%s\n\n【访客问题】\n%s", knowledgeContext, question)

	payload := map[string]any{
		"model": c.model,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt},
		},
		"temperature": 0.6,
	}
	if stream {
		payload["stream"] = true
	}
	if c.legacyChat {
		payload["thinking"] = map[string]string{"type": "disabled"}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	// http请求描述
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)

	client := c.httpClient
	if stream {
		client = c.streamClient
		req.Header.Set("Accept", "text/event-stream")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("调用 DeepSeek API 失败: %w", err)
	}
	if resp.StatusCode >= 300 { // 表示请求状态不是成功
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
		return nil, fmt.Errorf("DeepSeek API 返回 HTTP %d: %s", resp.StatusCode, string(raw))
	}
	return resp, nil
}
