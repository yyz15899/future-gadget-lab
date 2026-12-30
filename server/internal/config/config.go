package config

import (
	"bufio"
	"log"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Port           string
	CORSOrigin     string
	ContentDir     string
	HugoRoot       string
	HugoBin        string
	HugoPublishDir string
	SQLitePath     string
	AdminToken     string
	TrustedProxies []string

	MilvusURL        string
	MilvusToken      string
	MilvusCollection string

	ArkAPIKey     string
	ArkEmbedURL   string
	ArkEmbedModel string
	ArkEmbedDim   int

	DeepSeekAPIKey  string
	DeepSeekBaseURL string
	DeepSeekModel   string
}

// Load 先尝试加载本地 .env，再读取环境变量（系统环境变量优先级更高）
func Load() Config {
	loadDotEnv(".env")
	return Config{
		Port:           getEnv("PORT", "8080"),
		CORSOrigin:     getEnv("CORS_ORIGIN", "http://localhost:1313"), // 允许跨域调用后端 API 的前端来源
		ContentDir:     getEnv("CONTENT_DIR", "../content"),            // Markdown 文章目录，用于读写文章和同步索引
		HugoRoot:       getEnv("HUGO_ROOT", ".."),                      // Hugo 站点根目录，通常是 hugo.toml 所在目录
		HugoBin:        getEnv("HUGO_BIN", "hugo"),                     // Hugo 命令名，或 hugo.exe 的绝对路径
		HugoPublishDir: getEnv("HUGO_PUBLISH_DIR", "public"),           // 生成的静态页面输出目录，相对 HugoRoot
		SQLitePath:     getEnv("SQLITE_PATH", "./blog.db"),
		AdminToken:     getEnv("ADMIN_TOKEN", ""),
		TrustedProxies: trustedProxies(), // 允许的反代IP

		MilvusURL:        strings.TrimRight(getEnv("MILVUS_URL", "http://localhost:19530"), "/"),
		MilvusToken:      getEnv("MILVUS_TOKEN", ""),
		MilvusCollection: getEnv("MILVUS_COLLECTION", "lab_blog_posts"),

		ArkAPIKey:     getEnv("ARK_API_KEY", ""),
		ArkEmbedURL:   getEnv("ARK_EMBED_URL", "https://ark.cn-beijing.volces.com/api/v3/embeddings/multimodal"),
		ArkEmbedModel: getEnv("ARK_EMBED_MODEL", "doubao-embedding-vision-251215"),
		ArkEmbedDim:   getEnvInt("ARK_EMBED_DIM", 0),

		DeepSeekAPIKey:  getEnv("DEEPSEEK_API_KEY", ""),
		DeepSeekBaseURL: strings.TrimRight(getEnv("DEEPSEEK_BASE_URL", "https://api.deepseek.com"), "/"),
		DeepSeekModel:   getEnv("DEEPSEEK_MODEL", "deepseek-chat"),
	}
}

func trustedProxies() []string {
	var proxies []string
	for item := range strings.SplitSeq(os.Getenv("TRUSTED_PROXIES"), ",") {
		if proxy := strings.TrimSpace(item); proxy != "" {
			proxies = append(proxies, proxy)
		}
	}
	return proxies
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text()) // 去除开头结尾空格
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=") // 按照第一个`=`拆成K,V
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if k != "" && os.Getenv(k) == "" {
			_ = os.Setenv(k, v) // 键名非空，且环境变量未设置或值为空时才写入（不覆盖已有非空值）
		}
	}
	if err := scanner.Err(); err != nil {
		log.Printf("读取环境变量文件 %q 时失败: %v", path, err)
	}
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}
