package store

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	_ "modernc.org/sqlite"
)

type PostMeta struct {
	Slug  string `json:"slug"`
	Title string `json:"title,omitempty"`
	Views int64  `json:"views"`
	Likes int64  `json:"likes"`
	Liked bool   `json:"liked"`
}

type SiteStats struct {
	TotalPosts int64  `json:"total_posts"`
	TotalViews int64  `json:"total_views"`
	TotalLikes int64  `json:"total_likes"`
	Divergence string `json:"divergence"`
}

type SQLiteStore struct {
	db *sql.DB
}

// 初始化SQLite
func NewSQLiteStore(path string) (*SQLiteStore, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// SQLite 单连接写入更稳定，避免并发锁冲突
	db.SetMaxOpenConns(1)

	s := &SQLiteStore{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

func (s *SQLiteStore) migrate() error {
	schema := `
	CREATE TABLE IF NOT EXISTS post_stats (
		slug       TEXT PRIMARY KEY,
		title      TEXT NOT NULL DEFAULT '',
		views      INTEGER NOT NULL DEFAULT 0,
		likes      INTEGER NOT NULL DEFAULT 0,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS like_logs (
		slug       TEXT NOT NULL,
		ip         TEXT NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (slug, ip)
	);
	-- 文章索引状态表 (文章自上次成功同步以来，有没有发生变化？)
	CREATE TABLE IF NOT EXISTS index_state (
		slug         TEXT PRIMARY KEY,
		title        TEXT NOT NULL DEFAULT '',
		content_hash TEXT NOT NULL,
		updated_at   DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	-- 文章向量状态表 (负责记录文章向量的同步情况,pending=1 表示后续需要同步)
	CREATE TABLE IF NOT EXISTS index_vectors (
		slug        TEXT PRIMARY KEY,
		chunk_count INTEGER NOT NULL,
		pending     INTEGER NOT NULL
	);

	CREATE TABLE IF NOT EXISTS comments (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		slug       TEXT NOT NULL,
		author     TEXT NOT NULL,
		content    TEXT NOT NULL,
		created_at TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS comments_slug_id ON comments (slug, id DESC);

	CREATE TABLE IF NOT EXISTS moments (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		content    TEXT NOT NULL,
		created_at TEXT NOT NULL
	);

	-- 清理误写入的非文章功能页统计，防止 /admin/ 等私密路径混入公开热榜
	DELETE FROM post_stats
	WHERE slug IN ('/', '/admin/', '/moments/', '/collections/', '/about/', '/archives/')
	   OR slug LIKE '/admin/%'
	   OR slug LIKE '/tags/%'
	   OR slug LIKE '/categories/%';
	`
	_, err := s.db.Exec(schema)
	return err
}

const publicPostSlugFilter = `
	slug NOT IN ('/', '/admin/', '/moments/', '/collections/', '/about/', '/archives/')
	AND slug NOT LIKE '/admin/%'
	AND slug NOT LIKE '/tags/%'
	AND slug NOT LIKE '/categories/%'
`

// GetPostMeta获取文章元数据
func (s *SQLiteStore) GetPostMeta(slug, ip string) (PostMeta, error) {
	meta := PostMeta{Slug: slug}
	err := s.db.QueryRow(
		`SELECT title, views, likes FROM post_stats WHERE slug = ?`, slug,
	).Scan(&meta.Title, &meta.Views, &meta.Likes)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return meta, err
	}

	var exists int
	// 判断指定的slug,ip是否已经存在于like_logs表中
	err = s.db.QueryRow(
		`SELECT 1 FROM like_logs WHERE slug = ? AND ip = ?`, slug, ip,
	).Scan(&exists)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		log.Printf("SQL执行异常: %v", err)
		return PostMeta{}, err
	}
	if err == nil {
		meta.Liked = true
	}
	return meta, nil
}

func (s *SQLiteStore) IncView(slug, title string) (int64, error) {
	_, err := s.db.Exec(`
		INSERT INTO post_stats (slug, title, views, likes, updated_at)
		VALUES (?, ?, 1, 0, ?)
		ON CONFLICT(slug) DO UPDATE SET
			title = CASE WHEN excluded.title != '' THEN excluded.title ELSE post_stats.title END,
			views = post_stats.views + 1,
			updated_at = excluded.updated_at
	`, slug, title, time.Now())
	if err != nil {
		return 0, err
	}
	var views int64
	err = s.db.QueryRow(`SELECT views FROM post_stats WHERE slug = ?`, slug).Scan(&views)
	return views, err
}

// ToggleLike 同 IP 点过赞则取消赞，未点过则 +1（防刷又方便测试）
func (s *SQLiteStore) ToggleLike(slug, title, ip string) (PostMeta, error) {
	tx, err := s.db.Begin() // 开启事务
	if err != nil {
		return PostMeta{}, err
	}
	defer tx.Rollback()

	_, err = tx.Exec(`
		INSERT INTO post_stats (slug, title, views, likes, updated_at)
		VALUES (?, ?, 0, 0, ?)
		ON CONFLICT(slug) DO UPDATE SET	
			title = CASE WHEN excluded.title != '' THEN excluded.title ELSE post_stats.title END,
			updated_at = excluded.updated_at
	`, slug, title, time.Now())
	if err != nil {
		return PostMeta{}, err
	}

	var exists int
	//	该slug,ip对应的文档是否已经点赞
	alreadyLiked := tx.QueryRow(`SELECT 1 FROM like_logs WHERE slug = ? AND ip = ?`, slug, ip).Scan(&exists) == nil

	var liked bool
	//  已经点过赞
	if alreadyLiked {
		if _, err := tx.Exec(`DELETE FROM like_logs WHERE slug = ? AND ip = ?`, slug, ip); err != nil {
			return PostMeta{}, err
		}
		if _, err := tx.Exec(`UPDATE post_stats SET likes = MAX(0, likes - 1), updated_at = ? WHERE slug = ?`, time.Now(), slug); err != nil {
			return PostMeta{}, err
		}
		liked = false
	} else { // 没有点赞 或者点踩
		if _, err := tx.Exec(`INSERT INTO like_logs (slug, ip, created_at) VALUES (?, ?, ?)`, slug, ip, time.Now()); err != nil {
			return PostMeta{}, err
		}
		if _, err := tx.Exec(`UPDATE post_stats SET likes = likes + 1, updated_at = ? WHERE slug = ?`, time.Now(), slug); err != nil {
			return PostMeta{}, err
		}
		liked = true
	}

	meta := PostMeta{Slug: slug, Liked: liked}
	if err := tx.QueryRow(`SELECT title, views, likes FROM post_stats WHERE slug = ?`, slug).Scan(&meta.Title, &meta.Views, &meta.Likes); err != nil {
		return PostMeta{}, err
	}
	if err := tx.Commit(); err != nil {
		return PostMeta{}, err
	}
	return meta, nil
}

// GetTopPosts 按热度（likes*3 + views）返回热门档案 Top N（排除功能页与管理后台）
func (s *SQLiteStore) GetTopPosts(limit int) ([]PostMeta, error) {
	if limit <= 0 || limit > 20 {
		limit = 5
	}
	// 查询多行
	rows, err := s.db.Query(`
		SELECT slug, title, views, likes
		FROM post_stats
		WHERE `+publicPostSlugFilter+`
		ORDER BY (likes * 3 + views) DESC, updated_at DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make([]PostMeta, 0, limit)
	for rows.Next() {
		var m PostMeta
		if err := rows.Scan(&m.Slug, &m.Title, &m.Views, &m.Likes); err != nil {
			return nil, err
		}
		res = append(res, m)
	}
	return res, rows.Err()
}

// 全站统计（仅统计正文文章，不含后台和功能页）
func (s *SQLiteStore) GetSiteStats() (SiteStats, error) {
	var st SiteStats
	st.Divergence = "1.048596"
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM index_state`).Scan(&st.TotalPosts)
	_ = s.db.QueryRow(`SELECT COALESCE(SUM(views), 0), COALESCE(SUM(likes), 0) FROM post_stats WHERE ` + publicPostSlugFilter).Scan(&st.TotalViews, &st.TotalLikes)
	return st, nil
}
