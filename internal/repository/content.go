package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

type ContentRepository struct {
	db *sql.DB
}

func NewContentRepository(db *sql.DB) *ContentRepository {
	return &ContentRepository{db: db}
}

// GetUnwatchedByUserID fetches top 100 popular content excluding already watched items
func (r *ContentRepository) GetUnwatchedByUserID(ctx context.Context, userID int64) ([]Content, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, title, genre, popularity_score, created_at
		FROM content
		WHERE id NOT IN (
			SELECT content_id FROM user_watch_history WHERE user_id = $1
		)
		ORDER BY popularity_score DESC
		LIMIT 100
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("get unwatched content: %w", err)
	}
	defer rows.Close()

	var contents []Content
	for rows.Next() {
		var c Content
		if err := rows.Scan(&c.ID, &c.Title, &c.Genre, &c.PopularityScore, &c.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan content: %w", err)
		}
		contents = append(contents, c)
	}
	return contents, nil
}

// GetUnwatchedBulk fetches unwatched content for multiple users at once (avoids N+1)
// Strategy: fetch all content + all watched IDs per user, then filter in Go
func (r *ContentRepository) GetUnwatchedBulk(ctx context.Context, userIDs []int64) (map[int64][]Content, error) {
	if len(userIDs) == 0 {
		return map[int64][]Content{}, nil
	}

	// fetch all content ordered by popularity
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, title, genre, popularity_score, created_at
		FROM content
		ORDER BY popularity_score DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("get all content: %w", err)
	}
	defer rows.Close()

	var allContent []Content
	for rows.Next() {
		var c Content
		if err := rows.Scan(&c.ID, &c.Title, &c.Genre, &c.PopularityScore, &c.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan content: %w", err)
		}
		allContent = append(allContent, c)
	}
	rows.Close()

	// fetch watched content_ids for all users in one query
	placeholders := make([]string, len(userIDs))
	args := make([]interface{}, len(userIDs))
	for i, id := range userIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}

	watchedRows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT user_id, content_id FROM user_watch_history
		WHERE user_id IN (%s)
	`, strings.Join(placeholders, ",")), args...)
	if err != nil {
		return nil, fmt.Errorf("get watched ids: %w", err)
	}
	defer watchedRows.Close()

	watched := make(map[int64]map[int64]bool)
	for watchedRows.Next() {
		var uid, cid int64
		if err := watchedRows.Scan(&uid, &cid); err != nil {
			return nil, fmt.Errorf("scan watched: %w", err)
		}
		if watched[uid] == nil {
			watched[uid] = make(map[int64]bool)
		}
		watched[uid][cid] = true
	}

	// build per-user unwatched list (top 100)
	result := make(map[int64][]Content, len(userIDs))
	for _, uid := range userIDs {
		watchedByUser := watched[uid]
		count := 0
		for _, c := range allContent {
			if count >= 100 {
				break
			}
			if !watchedByUser[c.ID] {
				result[uid] = append(result[uid], c)
				count++
			}
		}
	}
	return result, nil
}
