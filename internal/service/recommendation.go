package service

import (
	"context"
	"fmt"
	"sync"
	"time"

	"recommendation-service/internal/cache"
	"recommendation-service/internal/model"
	"recommendation-service/internal/repository"
)

const (
	defaultLimit  = 10
	maxLimit      = 50
	workerCount   = 10
	requestTimeout = 5 * time.Second
)

type RecommendationService struct {
	userRepo    *repository.UserRepository
	contentRepo *repository.ContentRepository
	historyRepo *repository.WatchHistoryRepository
	scorer      *model.Scorer
	cache       *cache.Cache
}

func NewRecommendationService(
	userRepo *repository.UserRepository,
	contentRepo *repository.ContentRepository,
	historyRepo *repository.WatchHistoryRepository,
	scorer *model.Scorer,
	cache *cache.Cache,
) *RecommendationService {
	return &RecommendationService{
		userRepo:    userRepo,
		contentRepo: contentRepo,
		historyRepo: historyRepo,
		scorer:      scorer,
		cache:       cache,
	}
}

type RecommendationResult struct {
	UserID          int64
	Recommendations []model.Recommendation
	CacheHit        bool
	GeneratedAt     time.Time
}

type BatchUserResult struct {
	UserID          int64                  `json:"user_id"`
	Recommendations []model.Recommendation `json:"recommendations,omitempty"`
	Status          string                 `json:"status"`
	Error           string                 `json:"error,omitempty"`
	Message         string                 `json:"message,omitempty"`
}

// GetForUser returns recommendations for a single user (with cache)
func (s *RecommendationService) GetForUser(ctx context.Context, userID int64, limit int) (*RecommendationResult, error) {
	limit = clampLimit(limit)

	// cache check
	recs, hit, err := s.cache.Get(ctx, userID, limit)
	if err == nil && hit {
		return &RecommendationResult{
			UserID:          userID,
			Recommendations: recs,
			CacheHit:        true,
			GeneratedAt:     time.Now(),
		}, nil
	}

	// fetch user
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}
	if user == nil {
		return nil, ErrUserNotFound
	}

	// fetch watch history + candidates
	history, err := s.historyRepo.GetByUserID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get watch history: %w", err)
	}

	candidates, err := s.contentRepo.GetUnwatchedByUserID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get candidates: %w", err)
	}

	// score
	recs, err = s.scorer.Generate(ctx, user, history, candidates, limit)
	if err != nil {
		return nil, ErrModelUnavailable
	}

	// store in cache (best-effort)
	_ = s.cache.Set(ctx, userID, limit, recs)

	return &RecommendationResult{
		UserID:          userID,
		Recommendations: recs,
		CacheHit:        false,
		GeneratedAt:     time.Now(),
	}, nil
}

// GetBatch returns recommendations for a page of users concurrently
func (s *RecommendationService) GetBatch(ctx context.Context, page, limit int) ([]BatchUserResult, int, error) {
	users, total, err := s.userRepo.GetPaginated(ctx, page, limit)
	if err != nil {
		return nil, 0, fmt.Errorf("get paginated users: %w", err)
	}
	if len(users) == 0 {
		return []BatchUserResult{}, total, nil
	}

	// prefetch watch histories and candidates in bulk (avoid N+1)
	userIDs := make([]int64, len(users))
	for i, u := range users {
		userIDs[i] = u.ID
	}

	historiesByUser, err := s.historyRepo.GetBulkByUserIDs(ctx, userIDs)
	if err != nil {
		return nil, 0, fmt.Errorf("get bulk histories: %w", err)
	}

	candidatesByUser, err := s.contentRepo.GetUnwatchedBulk(ctx, userIDs)
	if err != nil {
		return nil, 0, fmt.Errorf("get bulk candidates: %w", err)
	}

	// bounded worker pool
	type job struct {
		user repository.User
	}

	jobs := make(chan job, len(users))
	resultsCh := make(chan BatchUserResult, len(users))

	var wg sync.WaitGroup
	for range workerCount {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				result := s.processUserBatch(ctx, j.user, historiesByUser[j.user.ID], candidatesByUser[j.user.ID])
				resultsCh <- result
			}
		}()
	}

	for _, u := range users {
		jobs <- job{user: u}
	}
	close(jobs)

	wg.Wait()
	close(resultsCh)

	results := make([]BatchUserResult, 0, len(users))
	for r := range resultsCh {
		results = append(results, r)
	}

	return results, total, nil
}

func (s *RecommendationService) processUserBatch(ctx context.Context, user repository.User, history []repository.WatchHistory, candidates []repository.Content) BatchUserResult {
	tctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	recs, err := s.scorer.Generate(tctx, &user, history, candidates, defaultLimit)
	if err != nil {
		errCode := "model_inference_failed"
		if tctx.Err() != nil {
			errCode = "model_inference_timeout"
		}
		return BatchUserResult{
			UserID:  user.ID,
			Status:  "failed",
			Error:   errCode,
			Message: err.Error(),
		}
	}

	return BatchUserResult{
		UserID:          user.ID,
		Recommendations: recs,
		Status:          "success",
	}
}

func clampLimit(limit int) int {
	if limit <= 0 {
		return defaultLimit
	}
	if limit > maxLimit {
		return maxLimit
	}
	return limit
}
