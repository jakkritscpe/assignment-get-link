package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

type WatchHistoryRepository struct {
	db *sql.DB
}

func NewWatchHistoryRepository(db *sql.DB) *WatchHistoryRepository {
	return &WatchHistoryRepository{db: db}
}

// GetByUserID fetches last 50 watched items with genre info
func (r *WatchHistoryRepository) GetByUserID(ctx context.Context, userID int64) ([]WatchHistory, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT c.id, c.genre, uwh.watched_at
		FROM user_watch_history uwh
		JOIN content c ON uwh.content_id = c.id
		WHERE uwh.user_id = $1
		ORDER BY uwh.watched_at DESC
		LIMIT 50
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("get watch history: %w", err)
	}
	defer rows.Close()

	var history []WatchHistory
	for rows.Next() {
		var h WatchHistory
		if err := rows.Scan(&h.ContentID, &h.Genre, &h.WatchedAt); err != nil {
			return nil, fmt.Errorf("scan watch history: %w", err)
		}
		history = append(history, h)
	}
	return history, nil
}

// GetBulkByUserIDs fetches watch history for multiple users at once (avoids N+1)
func (r *WatchHistoryRepository) GetBulkByUserIDs(ctx context.Context, userIDs []int64) (map[int64][]WatchHistory, error) {
	if len(userIDs) == 0 {
		return map[int64][]WatchHistory{}, nil
	}

	placeholders := make([]string, len(userIDs))
	args := make([]interface{}, len(userIDs))
	for i, id := range userIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}

	query := fmt.Sprintf(`
		SELECT uwh.user_id, c.id, c.genre, uwh.watched_at
		FROM user_watch_history uwh
		JOIN content c ON uwh.content_id = c.id
		WHERE uwh.user_id IN (%s)
		ORDER BY uwh.user_id, uwh.watched_at DESC
	`, strings.Join(placeholders, ","))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get bulk watch history: %w", err)
	}
	defer rows.Close()

	result := make(map[int64][]WatchHistory)
	for rows.Next() {
		var userID int64
		var h WatchHistory
		if err := rows.Scan(&userID, &h.ContentID, &h.Genre, &h.WatchedAt); err != nil {
			return nil, fmt.Errorf("scan bulk watch history: %w", err)
		}
		result[userID] = append(result[userID], h)
	}
	return result, nil
}

func (r *WatchHistoryRepository) Add(ctx context.Context, userID, contentID int64) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO user_watch_history (user_id, content_id) VALUES ($1, $2)
	`, userID, contentID)
	if err != nil {
		return fmt.Errorf("add watch history: %w", err)
	}
	return nil
}
