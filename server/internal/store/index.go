package store

import (
	"context"
	"time"
)

type IndexState struct {
	Hash       string
	ChunkCount int
	Pending    bool
}

func (s *SQLiteStore) IndexStates(ctx context.Context) (map[string]IndexState, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT slug, content_hash, COALESCE(chunk_count, 1), COALESCE(pending, 0)
		FROM index_state LEFT JOIN index_vectors USING (slug)
		UNION ALL
		SELECT slug, '', chunk_count, pending
		FROM index_vectors WHERE slug NOT IN (SELECT slug FROM index_state)
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	states := make(map[string]IndexState)
	for rows.Next() { // 移动到下一行执行结果
		var slug string
		var state IndexState
		if err := rows.Scan(&slug, &state.Hash, &state.ChunkCount, &state.Pending); err != nil {
			return nil, err
		}
		states[slug] = state
	}
	return states, rows.Err()
}

// MarkIndexPending 先记录可能写入的分块范围，以便失败后继续清理或重试。
func (s *SQLiteStore) MarkIndexPending(ctx context.Context, slug string, chunkCount int) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO index_vectors (slug, chunk_count, pending) VALUES (?, ?, 1)
		ON CONFLICT(slug) DO UPDATE SET chunk_count = MAX(chunk_count, excluded.chunk_count), pending = 1
	`, slug, chunkCount)
	return err
}

func (s *SQLiteStore) SaveIndexState(ctx context.Context, slug, title, hash string, chunkCount int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := time.Now()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO index_state (slug, title, content_hash, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(slug) DO UPDATE SET
			title = excluded.title,
			content_hash = excluded.content_hash,
			updated_at = excluded.updated_at
	`, slug, title, hash, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE index_vectors SET chunk_count = ?, pending = 0 WHERE slug = ?
	`, chunkCount, slug); err != nil {
		return err
	}
	// 让尚未被访问的文章也能出现在热门榜里。
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO post_stats (slug, title, views, likes, updated_at)
		VALUES (?, ?, 0, 0, ?)
		ON CONFLICT(slug) DO UPDATE SET
			title = CASE WHEN excluded.title != '' THEN excluded.title ELSE post_stats.title END
	`, slug, title, now); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLiteStore) DeleteIndexState(ctx context.Context, slug string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM index_state WHERE slug = ?`, slug); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM index_vectors WHERE slug = ?`, slug); err != nil {
		return err
	}
	return tx.Commit()
}
