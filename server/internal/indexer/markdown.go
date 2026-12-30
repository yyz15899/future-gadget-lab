package indexer

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"

	"my-blog-api/internal/frontmatter"
)

type mdDoc struct {
	Title       string
	Description string
	Draft       bool
	Body        string
}

// 传入md 解析出元数据
func parseMarkdown(raw, path string) (mdDoc, error) {
	fields, err := frontmatter.Parse(raw) // 解析出元数据(meta)和正文(body)
	if err != nil {
		return mdDoc{}, fmt.Errorf("解析 front matter 失败: %w", err)
	}
	base := filepath.Base(path) // 获取路径中最后一段文件名
	// filepath.Base("/blog/content/hello.md") // "hello.md"
	title := strings.TrimSuffix(base, filepath.Ext(base)) // 去除拓展名(.md) 作为title
	if title == "" {
		title = base
	}
	if configuredTitle, ok := fields.Get("title").(string); ok && strings.TrimSpace(configuredTitle) != "" {
		title = configuredTitle
	}
	description, _ := fields.Get("description").(string)
	return mdDoc{
		Title: title, Description: description,
		Draft: strings.EqualFold(strings.TrimSpace(fmt.Sprint(fields.Get("draft"))), "true"),
		Body:  strings.ReplaceAll(fields.Body, "\r\n", "\n"),
	}, nil
}

// 文章分块
type markdownChunk struct {
	Heading string // 分块所属的章节标题
	Text    string // 分块的具体文本内容
}

// 文档(Post)分块
func chunkMarkdown(doc mdDoc) []markdownChunk {
	body := []byte(doc.Body)
	// 这里的root是一个文档中的`根节点`
	root := goldmark.DefaultParser().Parse(text.NewReader(body))
	// 创建md解析器(默认配置) 之后执行md解析(Parse) 生成AST(抽象语法树)
	var chunks []markdownChunk
	var h2, heading string // 2 3等低级标题在这里地位一样
	start := 0             // 后续拿到的是startOfline符号前一篇标题的首字符(可能是#)
	// 遍历每个文件的 第一层直接子节点 (NextSibling会继续走同级节点)
	for node := root.FirstChild(); node != nil; node = node.NextSibling() {
		h, ok := node.(*ast.Heading) // 类型断言 跳过非标题节点 非2,3级标题以及没有文本行(h.Lines())的标题
		if !ok || (h.Level != 2 && h.Level != 3) || h.Lines().Len() == 0 {
			continue
		}
		//  根据标题文本的起始位置，向前寻找最近的换行符(+1可以保证定位到标题行的首字符)，定位标题整行的起点（包含 # 标记）
		startOfLine := strings.LastIndexByte(doc.Body[:h.Lines().At(0).Start], '\n') + 1
		// 截取上一个章节的完整内容，并进行分块保存
		chunks = appendChunks(chunks, heading, doc.Body[start:startOfLine])
		start = startOfLine // 更新下个标题首字符
		var title strings.Builder
		for i := 0; i < h.Lines().Len(); i++ {
			line := h.Lines().At(i)
			title.Write(line.Value(body))
		}
		heading = strings.Join(strings.Fields(title.String()), " ")
		if h.Level == 2 {
			h2 = heading
		} else if h2 != "" {
			heading = h2 + " / " + heading
		}
	}
	chunks = appendChunks(chunks, heading, doc.Body[start:])
	if len(chunks) == 0 {
		chunks = appendChunks(chunks, "", doc.Description)
	}
	if len(chunks) == 0 {
		chunks = appendChunks(chunks, "", doc.Title)
	}
	return chunks
}

func appendChunks(chunks []markdownChunk, heading, section string) []markdownChunk {
	const maxRunes, overlap = 1500, 80
	runes := []rune(strings.TrimSpace(section)) // string转Unicode
	for len(runes) > maxRunes {                 // 只要一块字符超过1500个,就执行后续的循环
		end := maxRunes
		for i := maxRunes - 1; i > maxRunes-200; i-- {
			// 这里会判断 分割位置是否为一个字符类型(例如`B+Tree作为索引...` 从B+中间切开,影响语义)
			// 因此会有200距离的容错(找到换行符位置,开始执行切割,如果没有,直接退出函数)
			if unicode.IsSpace(runes[i]) { // 找到空白字符(\n,'',等) 返回false
				end = i + 1
				break
			}
		}
		chunks = append(chunks, markdownChunk{Heading: heading, Text: strings.TrimSpace(string(runes[:end]))})
		runes = runes[end-overlap:] // 切割后的切片内容
	}
	if len(runes) > 0 {
		chunks = append(chunks, markdownChunk{Heading: heading, Text: strings.TrimSpace(string(runes))})
	}
	return chunks
}

func truncateRunes(s string, limit int) string {
	for i := range s {
		if limit == 0 {
			return s[:i] + "..."
		}
		limit--
	}
	return s
}
