package publishing

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Build 从站点根目录执行 Hugo，删文时清理该文章的旧 HTML。
func (e Editor) Build(ctx context.Context, removedPath string) error {
	contentDir, err := filepath.Abs(e.ContentDir)
	if err != nil {
		return err
	}
	publishDir := e.PublishDir
	if publishDir == "" {
		publishDir = "public"
	}
	if !filepath.IsAbs(publishDir) { // 判断是否为相对路径
		publishDir = filepath.Join(e.HugoRoot, publishDir)
	}
	publishDir, err = filepath.Abs(publishDir)
	if err != nil {
		return err
	}
	args := []string{"--contentDir", contentDir, "--destination", publishDir}
	bin := e.HugoBin
	if bin == "" {
		bin = "hugo"
	}
	cmd := exec.CommandContext(ctx, bin, args...) // 终端执行: `hugo --contentDir "D:\Projects\my-blog\content" --destination "D:\Projects\my-blog\public"`
	cmd.Dir = e.HugoRoot
	cmd.Env = slices.DeleteFunc(cmd.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(name) {
		case "ADMIN_TOKEN", "ARK_API_KEY", "DEEPSEEK_API_KEY", "MILVUS_TOKEN":
			return true
		default:
			return false
		}
	})
	// removePath指向需要删除的文件路径
	if removedPath == "" {
		return runHugo(ctx, cmd)
	}
	section, slug, ok := strings.Cut(strings.Trim(removedPath, "/"), "/")
	if !ok || !validSegment(section) || !validSlug(slug) {
		return ErrInvalidPost
	}
	public, err := os.OpenRoot(publishDir)
	if errors.Is(err, fs.ErrNotExist) {
		return runHugo(ctx, cmd)
	}
	if err != nil {
		return err
	}
	defer public.Close()

	// 先移走旧文件。若其他内容使用同一路径，Hugo 可以正常生成新文件。
	pages := []string{filepath.Join(section, slug, "index.html"), filepath.Join(section, slug+".html")}
	backups, err := setAsidePages(public, pages)
	if err == nil {
		err = runHugo(ctx, cmd)
	}
	return errors.Join(err, finishPages(public, backups, err != nil))
}

// 执行Hugo构建
func runHugo(ctx context.Context, cmd *exec.Cmd) error {
	output, err := cmd.CombinedOutput() // 启动指令
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("Hugo 构建失败: %w %s", err, strings.TrimSpace(string(output[max(0, len(output)-1500):])))
	}
	return nil
}

type pageBackup struct {
	name, temporary string
}

func setAsidePages(root *os.Root, pages []string) ([]pageBackup, error) {
	var backups []pageBackup
	for _, name := range pages {
		info, err := root.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return backups, err
		}
		if !info.Mode().IsRegular() {
			return backups, fmt.Errorf("生成页面不是普通文件: %s", name)
		}
		temporary := filepath.Join(filepath.Dir(name), ".hugo-delete-"+rand.Text()+".tmp")
		if err := root.Rename(name, temporary); err != nil {
			return backups, err
		}
		backups = append(backups, pageBackup{name, temporary})
	}
	return backups, nil
}

func finishPages(root *os.Root, backups []pageBackup, restore bool) error {
	var result error
	for _, page := range backups {
		if restore {
			result = errors.Join(result, root.Rename(page.temporary, page.name))
		} else {
			result = errors.Join(result, root.Remove(page.temporary))
		}
	}
	return result
}
