package model

import (
	"context"
	"fmt"
	"math/rand"
	"sort"
	"time"

	"recommendation-service/internal/repository"
)

type Recommendation struct {
	ContentID       int64   `json:"content_id"`
	Title           string  `json:"title"`
	Genre           string  `json:"genre"`
	PopularityScore float64 `json:"popularity_score"`
	Score           float64 `json:"score"`
}

type Scorer struct {
	rng *rand.Rand
}

func NewScorer() *Scorer {
	return &Scorer{
		rng: rand.New(rand.NewSource(time.Now().UnixNano())),
	}
}

func (s *Scorer) Generate(ctx context.Context, user *repository.User, history []repository.WatchHistory, candidates []repository.Content, limit int) ([]Recommendation, error) {
	// simulate model latency 30-50ms
	delay := time.Duration(30+s.rng.Intn(21)) * time.Millisecond
	select {
	case <-time.After(delay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	// simulate 1.5% failure rate
	if s.rng.Float64() < 0.015 {
		return nil, fmt.Errorf("model inference failed")
	}

	genrePrefs := s.calcGenrePreferences(history)
	now := time.Now()

	scored := make([]Recommendation, 0, len(candidates))
	for _, c := range candidates {
		score := s.calcScore(c, genrePrefs, now)
		scored = append(scored, Recommendation{
			ContentID:       c.ID,
			Title:           c.Title,
			Genre:           c.Genre,
			PopularityScore: c.PopularityScore,
			Score:           score,
		})
	}

	sort.Slice(scored, func(i, j int) bool {
		return scored[i].Score > scored[j].Score
	})

	if limit > len(scored) {
		limit = len(scored)
	}
	return scored[:limit], nil
}

// calcGenrePreferences normalizes watch history into genre weights (0.0 - 1.0)
func (s *Scorer) calcGenrePreferences(history []repository.WatchHistory) map[string]float64 {
	counts := make(map[string]int)
	for _, h := range history {
		counts[h.Genre]++
	}

	total := len(history)
	if total == 0 {
		return map[string]float64{}
	}

	prefs := make(map[string]float64, len(counts))
	for genre, count := range counts {
		prefs[genre] = float64(count) / float64(total)
	}
	return prefs
}

func (s *Scorer) calcScore(c repository.Content, genrePrefs map[string]float64, now time.Time) float64 {
	// popularity component: 40%
	popularityComponent := c.PopularityScore * 0.4

	// genre match component: 35% (default 0.1 if genre not in history)
	genreWeight, ok := genrePrefs[c.Genre]
	if !ok {
		genreWeight = 0.1
	}
	genreComponent := genreWeight * 0.35

	// recency component: 15%
	daysSince := now.Sub(c.CreatedAt).Hours() / 24
	recencyFactor := 1.0 / (1.0 + daysSince/365.0)
	recencyComponent := recencyFactor * 0.15

	// exploration noise: 10%
	noise := (s.rng.Float64()*0.1 - 0.05) * 0.1

	return popularityComponent + genreComponent + recencyComponent + noise
}
