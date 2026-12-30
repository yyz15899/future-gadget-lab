package frontmatter

import (
	"fmt"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/pelletier/go-toml/v2"
)

// Document
//
//	├── Fields
//	│   ├── title
//	│   ├── description
//	│   ├── tags
//	│   └── draft
//	├── Body
//	│   └── 完整文章正文
//	└── delimiter
//	    └── +++ 或 ---
type Document struct {
	Fields    map[string]any // 元数据
	Body      string         // 正文
	delimiter string         // 元数据分隔符
}

// Parse 读取 Hugo 的 TOML(+++首尾) 或 YAML 页首(---首尾)，并保留原始正文(按照元数据的标识符 进行分段)
func Parse(raw string) (Document, error) {
	raw = strings.TrimPrefix(raw, "\uFEFF")
	// \uFEFF 是 UTF-8 的 BOM（字节顺序标记）,
	// 很多 Windows 编辑器（如记事本、Excel 导出）会在文件最开头偷偷加上这个不可见字符，不去掉的话容易导致第一行解析出错。
	delimiter, rest, _ := strings.Cut(raw, "\n")
	delimiter = strings.TrimRight(delimiter, " \t\r") // 此时确保第一行只有 +++ 三个字符 或者没有元素(不包含元数据)
	doc := Document{Fields: make(map[string]any), Body: raw, delimiter: "+++"}
	if delimiter != "+++" && delimiter != "---" { // 传入即使不是md文件也可以处理
		return doc, nil
	}
	// 到这里的文档都是存在元数据的 delimiter = +++ 或 ---
	var header strings.Builder
	for rest != "" {
		line, remaining, _ := strings.Cut(rest, "\n")
		if strings.TrimRight(line, " \t\r") == delimiter {
			// 开始解析元数据
			doc.Body = remaining
			doc.delimiter = delimiter
			var err error
			if delimiter == "+++" {
				err = toml.Unmarshal([]byte(header.String()), &doc.Fields)
			} else {
				err = yaml.Unmarshal([]byte(header.String()), &doc.Fields)
			}
			if doc.Fields == nil {
				doc.Fields = make(map[string]any)
			}
			return doc, err
		}
		header.WriteString(line)
		header.WriteByte('\n')
		rest = remaining
	}
	return doc, fmt.Errorf("front matter 缺少结束分隔符")
}

func (d Document) Get(key string) any {
	if value, ok := d.Fields[key]; ok {
		return value
	}
	for name, value := range d.Fields {
		if strings.EqualFold(name, key) {
			return value
		}
	}
	return nil
}

func (d Document) Set(key string, value any) {
	for name := range d.Fields {
		if name != key && strings.EqualFold(name, key) {
			delete(d.Fields, name)
		}
	}
	d.Fields[key] = value
}

func (d Document) Markdown() ([]byte, error) {
	var header []byte
	var err error
	if d.delimiter == "---" {
		header, err = yaml.Marshal(d.Fields)
	} else {
		header, err = toml.Marshal(d.Fields)
	}
	if err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, "%s\n%s\n%s\n%s", d.delimiter, strings.TrimRight(string(header), "\r\n"), d.delimiter, d.Body), nil
}
