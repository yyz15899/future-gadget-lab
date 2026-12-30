package llm

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"strings"
)

// OpenStream 在下游开始 SSE 响应前检查 DeepSeek 的 HTTP 响应。
func (c *DeepSeekClient) OpenStream(ctx context.Context, question, knowledgeContext string) (io.ReadCloser, error) {
	resp, err := c.postChat(ctx, question, knowledgeContext, true)
	if err != nil {
		return nil, err
	}
	if mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); mediaType != "text/event-stream" {
		resp.Body.Close()
		return nil, fmt.Errorf("DeepSeek 返回了无效的流式响应类型")
	}
	return resp.Body, nil
}

// ReadDeltas 转发 DeepSeek 的回答增量，空字符串表示 SSE 心跳。
func ReadDeltas(stream io.Reader, emit func(string) error) error {
	const maxEventBytes = 1 << 20
	scanner := bufio.NewScanner(stream)
	scanner.Buffer(make([]byte, 4096), maxEventBytes)
	var data strings.Builder
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, ":") {
			if err := emit(""); err != nil {
				return err
			}
			continue
		}
		if value, ok := strings.CutPrefix(line, "data:"); ok {
			value = strings.TrimPrefix(value, " ")
			if data.Len()+len(value)+1 > maxEventBytes {
				return fmt.Errorf("DeepSeek SSE 帧超过大小限制")
			}
			data.WriteString(value)
			data.WriteByte('\n')
			continue
		}
		if line != "" || data.Len() == 0 {
			continue
		}
		event := strings.TrimSpace(data.String())
		data.Reset()
		if event == "[DONE]" {
			return nil
		}
		if event == "" {
			continue
		}
		var chunk struct {
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(event), &chunk); err != nil {
			return fmt.Errorf("解析 DeepSeek SSE 帧失败: %w", err)
		}
		if chunk.Error != nil {
			return fmt.Errorf("DeepSeek SSE 返回错误: %s", chunk.Error.Message)
		}
		if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != "" {
			if err := emit(chunk.Choices[0].Delta.Content); err != nil {
				return err
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	// 某些代理会在末帧的空行前关闭响应。
	if strings.TrimSpace(data.String()) == "[DONE]" {
		return nil
	}
	return io.ErrUnexpectedEOF
}
