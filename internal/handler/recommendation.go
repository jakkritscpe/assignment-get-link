package handler

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"recommendation-service/internal/service"
)

type RecommendationHandler struct {
	svc *service.RecommendationService
}

func NewRecommendationHandler(svc *service.RecommendationService) *RecommendationHandler {
	return &RecommendationHandler{svc: svc}
}

func (h *RecommendationHandler) RegisterRoutes(r *gin.Engine) {
	r.GET("/users/:user_id/recommendations", h.GetForUser)
	r.GET("/recommendations/batch", h.GetBatch)
}

// GET /users/:user_id/recommendations?limit=10
func (h *RecommendationHandler) GetForUser(c *gin.Context) {
	userID, err := strconv.ParseInt(c.Param("user_id"), 10, 64)
	if err != nil || userID <= 0 {
		c.JSON(http.StatusBadRequest, errorResponse("invalid_parameter", "Invalid user_id parameter"))
		return
	}

	limit, err := parseLimit(c.Query("limit"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse("invalid_parameter", "Invalid limit parameter"))
		return
	}

	result, err := h.svc.GetForUser(c.Request.Context(), userID, limit)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUserNotFound):
			c.JSON(http.StatusNotFound, errorResponse("user_not_found", "User with ID "+strconv.FormatInt(userID, 10)+" does not exist"))
		case errors.Is(err, service.ErrModelUnavailable):
			c.JSON(http.StatusServiceUnavailable, errorResponse("model_unavailable", "Recommendation model is temporarily unavailable"))
		default:
			c.JSON(http.StatusInternalServerError, errorResponse("internal_error", "An unexpected error occurred"))
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"user_id":         result.UserID,
		"recommendations": result.Recommendations,
		"metadata": gin.H{
			"cache_hit":     result.CacheHit,
			"generated_at":  result.GeneratedAt.UTC().Format(time.RFC3339),
			"total_count":   len(result.Recommendations),
		},
	})
}

// GET /recommendations/batch?page=1&limit=20
func (h *RecommendationHandler) GetBatch(c *gin.Context) {
	page, err := parsePositiveInt(c.Query("page"), 1)
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse("invalid_parameter", "Invalid page parameter"))
		return
	}

	limit, err := parseBatchLimit(c.Query("limit"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse("invalid_parameter", "Invalid limit parameter"))
		return
	}

	start := time.Now()
	results, total, err := h.svc.GetBatch(c.Request.Context(), page, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, errorResponse("internal_error", "An unexpected error occurred"))
		return
	}

	successCount, failedCount := 0, 0
	for _, r := range results {
		if r.Status == "success" {
			successCount++
		} else {
			failedCount++
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"page":        page,
		"limit":       limit,
		"total_users": total,
		"results":     results,
		"summary": gin.H{
			"success_count":      successCount,
			"failed_count":       failedCount,
			"processing_time_ms": time.Since(start).Milliseconds(),
		},
		"metadata": gin.H{
			"generated_at": time.Now().UTC().Format(time.RFC3339),
		},
	})
}

func parseLimit(s string) (int, error) {
	if s == "" {
		return 0, nil
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < 1 {
		return 0, errors.New("invalid limit")
	}
	return v, nil
}

func parseBatchLimit(s string) (int, error) {
	if s == "" {
		return 20, nil
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < 1 || v > 100 {
		return 0, errors.New("invalid limit")
	}
	return v, nil
}

func parsePositiveInt(s string, defaultVal int) (int, error) {
	if s == "" {
		return defaultVal, nil
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < 1 {
		return 0, errors.New("invalid value")
	}
	return v, nil
}

func errorResponse(code, message string) gin.H {
	return gin.H{"error": code, "message": message}
}
