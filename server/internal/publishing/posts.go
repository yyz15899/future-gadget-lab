package publishing

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"my-blog-api/internal/frontmatter"
)

var (
	ErrInvalidPost = errors.New("section 和 slug 须使用小写字母、数字、连字符或下划线")
	ErrPostContent = errors.New("需要 title 和 content")
	ErrAmbiguous   = errors.New("slug 对应多个文章，请提供 section 或完整文章路径")
	ErrInvalidFile = errors.New("文章路径必须指向普通 Markdown 文件")
	ErrFrontMatter = errors.New("现有文章的 front matter 无法解析")
	postSegment    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,119}$`)
)

type Editor struct {
	ContentDir string // 存放开发者的md原文
	HugoRoot   string
	HugoBin    string
	PublishDir string // 存放Hugo构建生成的静态网站文件(基于ContentDir中的md)
}

// content/tech/mysql.md
//          ↑     ↑
//       section  slug

// 管理员提交修改
type PostInput struct {
	Section     string   `json:"section"` // 文章所属分区
	Slug        string   `json:"slug"`    // 访问标识
	Title       string   `json:"title"`
	Description *string  `json:"description"`
	Tags        []string `json:"tags"`
	Cover       *string  `json:"cover"`
	Content     *string  `json:"content"`
}

// 不包含正文(管理员获取文章列表)
type Post struct {
	Section     string   `json:"section"`
	Slug        string   `json:"slug"`
	Path        string   `json:"path"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Cover       string   `json:"cover"`
	Draft       bool     `json:"draft"`
}

// 管理员编辑文章使用
type PostDetail struct {
	Post
	Content string `json:"content"`
	Raw     string `json:"raw"`
}

// 定位文件使用
//
//	postRef{
//	    section: "tech",
//	    slug:    "mysql",
//	}
type postRef struct {
	section, slug string
}

func (r postRef) file() string { return filepath.Join(r.section, r.slug+".md") }
func (r postRef) path() string { return "/" + r.section + "/" + r.slug + "/" }

func validSegment(value string) bool {
	return postSegment.MatchString(value) && filepath.IsLocal(value) && filepath.IsLocal(value+".md")
	// 限制非法字符    防止路径穿越
}

func validSlug(value string) bool {
	return validSegment(value) && value != "index" && value != "collections"
}

// post列表
func (e Editor) ListPosts(section string) ([]Post, error) {
	if section != "" && !validSegment(section) {
		return nil, ErrInvalidPost
	}
	root, err := os.OpenRoot(e.ContentDir) // 严格限制范围(防止软链接跳转,用户输入本地地址)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	sections := []string{section}
	if section == "" {
		sections, err = listSections(root) // 查找需要找哪个分区(拿到这个root下的所有分区)
		if err != nil {
			return nil, err
		}
	}
	posts := make([]Post, 0)
	for _, name := range sections {
		if err := checkSection(root, name); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, err
		}
		entries, err := fs.ReadDir(root.FS(), name) // 指定目录下的所有子文件夹
		if err != nil {
			return nil, err
		}
		for _, entry := range entries { // 将子文件夹下的md文件的slug存入ref(通过md文件后缀判断)
			slug, markdown := strings.CutSuffix(entry.Name(), ".md") // 只保留第一层子目录中.md文件 并保存slug(就是文件名)
			if !markdown || !entry.Type().IsRegular() || !validSlug(slug) {
				continue
			}
			ref := postRef{name, slug}
			doc, _, err := readPost(root, ref)
			if err != nil {
				return nil, err
			}
			posts = append(posts, postMetadata(ref, doc))
		}
	}
	return posts, nil
}

func (e Editor) GetPost(section, slug string) (PostDetail, error) {
	root, err := os.OpenRoot(e.ContentDir)
	if err != nil {
		return PostDetail{}, err
	}
	defer root.Close()

	ref, err := resolvePost(root, section, slug)
	if err != nil {
		return PostDetail{}, err
	}
	doc, raw, err := readPost(root, ref)
	if err != nil {
		return PostDetail{}, err
	}
	return PostDetail{Post: postMetadata(ref, doc), Content: doc.Body, Raw: raw}, nil
}

// SavePost 新建或更新 Markdown，同目录临时文件写完后再替换正文。
func (e Editor) SavePost(input PostInput) (post Post, created bool, err error) {
	ref := postRef{input.Section, input.Slug}
	if !validSegment(ref.section) || !validSlug(ref.slug) {
		return post, false, ErrInvalidPost
	}
	title := strings.TrimSpace(input.Title)
	if title == "" || input.Content == nil {
		return post, false, ErrPostContent
	}
	root, err := os.OpenRoot(e.ContentDir)
	if err != nil {
		return post, false, err
	}
	defer root.Close()

	if err := root.Mkdir(ref.section, 0755); err != nil && !errors.Is(err, fs.ErrExist) {
		// 如果分区已经存在 则继续执行
		return post, false, err
	}
	doc, _, err := readPost(root, ref)
	switch {
	case errors.Is(err, fs.ErrNotExist): // 文章不存在 --> 直接新建(draft=false)
		created = true
		doc, _ = frontmatter.Parse("")
		doc.Set("date", time.Now().UTC().Format(time.RFC3339))
		doc.Set("draft", false)
	case err != nil:
		return post, false, err
	}
	doc.Set("title", title)
	if input.Description != nil {
		doc.Set("description", *input.Description)
	}
	if input.Tags != nil {
		doc.Set("tags", input.Tags)
	}
	if input.Cover != nil {
		doc.Set("cover", *input.Cover)
	}
	doc.Body = *input.Content
	raw, err := doc.Markdown()
	if err != nil {
		return post, false, err
	}
	if err := saveFile(root, ref.file(), raw); err != nil {
		return post, false, err
	}
	return postMetadata(ref, doc), created, nil
}

// DeletePost 删除普通文章文件。完整路径可用于重试此前已删除的文章发布。
func (e Editor) DeletePost(section, slug string) (path string, deleted bool, err error) {
	root, err := os.OpenRoot(e.ContentDir)
	if err != nil {
		return "", false, err
	}
	defer root.Close()
	ref, err := resolvePost(root, section, slug)
	if err != nil {
		return "", false, err
	}
	if err := checkPostFile(root, ref); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ref.path(), false, nil
		}
		return "", false, err
	}
	if err := root.Remove(ref.file()); err != nil {
		return "", false, err
	}
	return ref.path(), true, nil
}

// 整理postRef
func resolvePost(root *os.Root, section, slug string) (postRef, error) {
	slug = strings.Trim(slug, "/")
	if first, second, ok := strings.Cut(slug, "/"); ok {
		if section != "" && section != first {
			return postRef{}, ErrInvalidPost
		}
		section, slug = first, second
	}
	if !validSlug(slug) || (section != "" && !validSegment(section)) {
		return postRef{}, ErrInvalidPost
	}
	if section != "" {
		return postRef{section, slug}, nil
	}
	sections, err := listSections(root)
	if err != nil {
		return postRef{}, err
	}
	var found postRef
	for _, name := range sections {
		ref := postRef{name, slug}
		err := checkPostFile(root, ref)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return postRef{}, err
		}
		if found.section != "" {
			return postRef{}, ErrAmbiguous
		}
		found = ref
	}
	if found.section == "" {
		return postRef{}, fs.ErrNotExist
	}
	return found, nil
}

func listSections(root *os.Root) ([]string, error) {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	var sections []string
	for _, entry := range entries {
		if entry.IsDir() && validSegment(entry.Name()) {
			sections = append(sections, entry.Name())
		}
	}
	return sections, nil
}

func checkSection(root *os.Root, section string) error {
	info, err := root.Lstat(section)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return ErrInvalidFile
	}
	return nil
}

func checkPostFile(root *os.Root, ref postRef) error {
	if err := checkSection(root, ref.section); err != nil {
		return err
	}
	info, err := root.Lstat(ref.file())
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return ErrInvalidFile
	}
	return nil
}

// 读取指定的md文件
func readPost(root *os.Root, ref postRef) (frontmatter.Document, string, error) {
	if err := checkPostFile(root, ref); err != nil {
		return frontmatter.Document{}, "", err
	}
	raw, err := root.ReadFile(ref.file()) // raw是实际完整的正文内容
	if err != nil {
		return frontmatter.Document{}, "", err
	}
	doc, err := frontmatter.Parse(string(raw))
	if err != nil {
		return doc, string(raw), fmt.Errorf("%w: %v", ErrFrontMatter, err)
	}
	return doc, string(raw), nil
}

func postMetadata(ref postRef, doc frontmatter.Document) Post {
	post := Post{Section: ref.section, Slug: ref.slug, Path: ref.path(), Tags: []string{}}
	post.Title, _ = doc.Get("title").(string)
	if post.Title == "" {
		post.Title = ref.slug // 没有标题时使用slug
	}
	post.Description, _ = doc.Get("description").(string)
	post.Cover, _ = doc.Get("cover").(string)
	post.Draft = strings.EqualFold(strings.TrimSpace(fmt.Sprint(doc.Get("draft"))), "true")
	switch tags := doc.Get("tags").(type) {
	case []string:
		post.Tags = tags
	case []any:
		for _, tag := range tags {
			if value, ok := tag.(string); ok {
				post.Tags = append(post.Tags, value)
			}
		}
	}
	return post
}

// 保存文件 包括Save的图片和Update的md文件
func saveFile(root *os.Root, name string, content []byte) error {
	temp := filepath.Join(filepath.Dir(name), ".write-"+rand.Text()+".tmp")
	file, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	defer root.Remove(temp)
	defer file.Close()
	if _, err := file.Write(content); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return root.Rename(temp, name)
}
