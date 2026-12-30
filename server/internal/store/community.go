package store

import (
	"context"
	"database/sql"
	"time"
)

type Comment struct {
	ID        int64  `json:"id"`
	Slug      string `json:"slug"`
	Author    string `json:"author"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
}

type Moment struct {
	ID        int64  `json:"id"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
}

func (s *SQLiteStore) ListComments(ctx context.Context, slug string, maxID int64, limit int) ([]Comment, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, slug, author, content, created_at FROM comments
		WHERE slug = ? AND id <= ? ORDER BY id DESC LIMIT ?
	`, slug, maxID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]Comment, 0)
	for rows.Next() {
		var comment Comment
		if err := rows.Scan(&comment.ID, &comment.Slug, &comment.Author, &comment.Content, &comment.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, comment)
	}
	return list, rows.Err()
}

func (s *SQLiteStore) CreateComment(ctx context.Context, slug, author, content string) (Comment, error) {
	comment := Comment{
		Slug: slug, Author: author, Content: content,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	// RETURNING id 拿出数据库的主键id
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO comments (slug, author, content, created_at) VALUES (?, ?, ?, ?) RETURNING id
	`, comment.Slug, comment.Author, comment.Content, comment.CreatedAt).Scan(&comment.ID)
	return comment, err
}

func (s *SQLiteStore) DeleteComment(ctx context.Context, id int64) (bool, error) {
	return rowDeleted(s.db.ExecContext(ctx, `DELETE FROM comments WHERE id = ?`, id))
}

// 展示碎碎念
func (s *SQLiteStore) ListMoments(ctx context.Context, maxID int64, limit int) ([]Moment, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, content, created_at FROM moments WHERE id <= ? ORDER BY id DESC LIMIT ?
	`, maxID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]Moment, 0)
	for rows.Next() {
		var moment Moment
		if err := rows.Scan(&moment.ID, &moment.Content, &moment.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, moment)
	}
	return list, rows.Err()
}

func (s *SQLiteStore) CreateMoment(ctx context.Context, content string) (Moment, error) {
	moment := Moment{Content: content, CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO moments (content, created_at) VALUES (?, ?) RETURNING id
	`, moment.Content, moment.CreatedAt).Scan(&moment.ID)
	return moment, err
}

func (s *SQLiteStore) DeleteMoment(ctx context.Context, id int64) (bool, error) {
	return rowDeleted(s.db.ExecContext(ctx, `DELETE FROM moments WHERE id = ?`, id))
}

func rowDeleted(result sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count > 0, err
}
