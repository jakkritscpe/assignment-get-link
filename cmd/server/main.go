package main

import (
	"log"

	"github.com/gin-gonic/gin"

	"recommendation-service/internal/cache"
	"recommendation-service/internal/config"
	"recommendation-service/internal/database"
	"recommendation-service/internal/handler"
	"recommendation-service/internal/model"
	"recommendation-service/internal/repository"
	"recommendation-service/internal/service"
)

func main() {
	cfg := config.Load()

	db, err := database.NewPostgres(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("connect postgres: %v", err)
	}
	defer db.Close()

	if err := database.RunMigrations(db); err != nil {
		log.Fatalf("run migrations: %v", err)
	}

	rdb, err := database.NewRedis(cfg.RedisURL)
	if err != nil {
		log.Fatalf("connect redis: %v", err)
	}
	defer rdb.Close()

	// wire up layers
	userRepo := repository.NewUserRepository(db)
	contentRepo := repository.NewContentRepository(db)
	historyRepo := repository.NewWatchHistoryRepository(db)
	scorer := model.NewScorer()
	cacheLayer := cache.New(rdb)

	svc := service.NewRecommendationService(userRepo, contentRepo, historyRepo, scorer, cacheLayer)
	recHandler := handler.NewRecommendationHandler(svc)

	r := gin.Default()
	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok"})
	})
	recHandler.RegisterRoutes(r)

	log.Printf("server starting on :%s", cfg.Port)
	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatalf("run server: %v", err)
	}
}
