package publishing

import (
	"bytes"
	"crypto/rand"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	_ "golang.org/x/image/webp"
)

const MaxImageBytes = 10 << 20

var ErrImage = errors.New("图片须为 PNG、JPEG、GIF 或 WebP，边长至多 8192 像素，总像素至多 2500 万")

// SaveImage 校验图片并以生成的文件名写入 Hugo 的静态资源目录。
func (e Editor) SaveImage(contents []byte) (string, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(contents)) // 识别尺寸,格式
	if err != nil || cfg.Width < 1 || cfg.Height < 1 ||
		cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 25_000_000 {
		return "", ErrImage
	}
	var ext string
	switch format {
	case "jpeg":
		ext = ".jpg"
	case "png", "gif":
		ext = "." + format
	case "webp":
		ext = ".webp"
	default:
		return "", ErrImage
	}

	root, err := os.OpenRoot(e.HugoRoot)
	if err != nil {
		return "", err
	}
	defer root.Close()
	dir := ""
	for _, component := range []string{"static", "images", "uploads"} {
		// 主机创建目录(Mkdir)
		dir = filepath.Join(dir, component)
		if err := root.Mkdir(dir, 0755); err != nil && !errors.Is(err, fs.ErrExist) {
			return "", err
		}
		info, err := root.Lstat(dir)
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", ErrInvalidFile
		}
	}
	name := strings.ToLower(rand.Text()) + ext
	if err := saveFile(root, filepath.Join(dir, name), contents); err != nil {
		return "", err
	}
	return "/images/uploads/" + name, nil
}
