package publishing

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditPreservesMetadataAndResolvesArticlePath(t *testing.T) {
	root := t.TempDir()
	section := filepath.Join(root, "tech")
	if err := os.Mkdir(section, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(section, "hello.md")
	raw := "---\ntitle: Original\ndate: 2026-03-01\ndraft: true\ncategories: [Go]\ncustom: preserved\n---\n旧正文"
	if err := os.WriteFile(path, []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}
	editor := Editor{ContentDir: root}
	before, err := editor.GetPost("", "hello")
	if err != nil || before.Raw != raw || !before.Draft {
		t.Fatalf("failed to read original: %+v, %v", before, err)
	}
	content := "## 新正文"
	description := "摘要\n---\n第二段"
	post, created, err := editor.SavePost(PostInput{
		Section: "tech", Slug: "hello", Title: "更新", Content: &content, Description: &description,
	})
	if err != nil || created || post.Path != "/tech/hello/" {
		t.Fatalf("failed to update: %+v, %v", post, err)
	}
	after, err := editor.GetPost("", post.Path)
	if err != nil || !after.Draft || after.Content != content || after.Description != description ||
		!strings.Contains(after.Raw, "custom: preserved") || !strings.Contains(after.Raw, "categories:") {
		t.Fatalf("lost front matter during edit: %+v, %v", after, err)
	}
	if _, _, err := editor.SavePost(PostInput{Section: "ai", Slug: "hello", Title: "同名文章", Content: &content}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := editor.DeletePost("", "hello"); !errors.Is(err, ErrAmbiguous) {
		t.Fatalf("ambiguous slug was not rejected: %v", err)
	}
	if _, deleted, err := editor.DeletePost("", "/tech/hello/"); err != nil || !deleted {
		t.Fatalf("failed to delete selected article: %v", err)
	}
	if _, deleted, err := editor.DeletePost("", "/tech/hello/"); err != nil || deleted {
		t.Fatalf("failed to retry publication after deletion: %v", err)
	}
	if _, err := editor.GetPost("ai", "hello"); err != nil {
		t.Fatal(err)
	}
}

func TestHugoBuildPublishesAndRemovesOnlyArticleOutput(t *testing.T) {
	bin := os.Getenv("BLOG_TEST_HUGO")
	if bin == "" {
		t.Skip("set BLOG_TEST_HUGO to validate against the installed Hugo executable")
	}
	root := t.TempDir()
	for _, name := range []string{"content", "layouts", "static"} {
		if err := os.Mkdir(filepath.Join(root, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "hugo.toml"), []byte("baseURL = 'https://example.test/'\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "layouts", "page.html"), []byte("{{ .Content }}"), 0644); err != nil {
		t.Fatal(err)
	}
	editor := Editor{ContentDir: filepath.Join(root, "content"), HugoRoot: root, HugoBin: bin}
	content := "发布测试内容"
	post, _, err := editor.SavePost(PostInput{Section: "tech", Slug: "hello", Title: "标题", Content: &content})
	if err != nil {
		t.Fatal(err)
	}
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	asset, err := editor.SaveImage(pngData.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if err := editor.Build(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	publish := filepath.Join(root, "public")
	htmlPath := filepath.Join(publish, "tech", "hello", "index.html")
	html, err := os.ReadFile(htmlPath)
	if err != nil || !strings.Contains(string(html), content) {
		t.Fatalf("Hugo did not render the article: %v, %s", err, html)
	}
	kept := filepath.Join(publish, "keep.txt")
	if err := os.WriteFile(kept, []byte("manually placed"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := editor.DeletePost("", post.Path); err != nil {
		t.Fatal(err)
	}
	unavailable := editor
	unavailable.HugoBin = filepath.Join(root, "missing-hugo")
	if err := unavailable.Build(t.Context(), post.Path); err == nil {
		t.Fatal("expected Hugo to fail")
	}
	if _, err := os.Stat(htmlPath); err != nil {
		t.Fatalf("failed build lost the previous HTML: %v", err)
	}
	if err := editor.Build(t.Context(), post.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(htmlPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("deleted article still published: %v", err)
	}
	for _, path := range []string{kept, filepath.Join(publish, strings.TrimPrefix(asset, "/"))} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("lost an unrelated output: %v", err)
		}
	}
}
