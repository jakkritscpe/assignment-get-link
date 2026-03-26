package main

import (
	"database/sql"
	"fmt"
	"log"
	"math"
	"math/rand"
	"os"

	_ "github.com/lib/pq"
)

const fixedSeed = 42

var (
	genres            = []string{"action", "drama", "comedy", "thriller", "documentary", "romance", "sci-fi"}
	countries         = []string{"US", "GB", "CA", "AU", "DE", "TH", "JP", "FR", "BR", "KR"}
	subscriptionTypes = []string{"free", "basic", "premium"}
	subWeights        = []float64{0.5, 0.3, 0.2}
)

func main() {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		databaseURL = "postgresql://user:password@localhost:5432/recommendations?sslmode=disable"
	}

	db, err := sql.Open("postgres", databaseURL)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		log.Fatalf("ping db: %v", err)
	}

	rng := rand.New(rand.NewSource(fixedSeed))

	log.Println("truncating tables...")
	if _, err := db.Exec(`TRUNCATE user_watch_history, content, users RESTART IDENTITY CASCADE`); err != nil {
		log.Fatalf("truncate: %v", err)
	}

	log.Println("seeding users...")
	userIDs := seedUsers(db, rng, 20)

	log.Println("seeding content...")
	contentIDs := seedContent(db, rng, 50)

	log.Println("seeding watch history...")
	seedWatchHistory(db, rng, userIDs, contentIDs, 200)

	log.Println("seed complete")
}

func seedUsers(db *sql.DB, rng *rand.Rand, n int) []int64 {
	ids := make([]int64, 0, n)
	for range n {
		age := 18 + rng.Intn(48) // 18-65
		country := countries[rng.Intn(len(countries))]
		sub := weightedChoice(rng, subscriptionTypes, subWeights)

		var id int64
		err := db.QueryRow(
			`INSERT INTO users (age, country, subscription_type) VALUES ($1, $2, $3) RETURNING id`,
			age, country, sub,
		).Scan(&id)
		if err != nil {
			log.Fatalf("insert user: %v", err)
		}
		ids = append(ids, id)
	}
	log.Printf("  inserted %d users", n)
	return ids
}

func seedContent(db *sql.DB, rng *rand.Rand, n int) []int64 {
	ids := make([]int64, 0, n)
	for i := range n {
		genre := genres[rng.Intn(len(genres))]
		title := fmt.Sprintf("%s Title %d", capitalize(genre), i+1)

		// power-law distribution: most content has low score, few have high score
		popularity := math.Pow(rng.Float64(), 2)

		var id int64
		err := db.QueryRow(
			`INSERT INTO content (title, genre, popularity_score) VALUES ($1, $2, $3) RETURNING id`,
			title, genre, popularity,
		).Scan(&id)
		if err != nil {
			log.Fatalf("insert content: %v", err)
		}
		ids = append(ids, id)
	}
	log.Printf("  inserted %d content items", n)
	return ids
}

func seedWatchHistory(db *sql.DB, rng *rand.Rand, userIDs, contentIDs []int64, n int) {
	type pair struct{ u, c int64 }
	seen := make(map[pair]bool)

	inserted := 0
	for inserted < n {
		u := userIDs[rng.Intn(len(userIDs))]
		c := contentIDs[rng.Intn(len(contentIDs))]
		p := pair{u, c}
		if seen[p] {
			continue
		}
		seen[p] = true

		// random watched_at within the last 2 years
		daysAgo := rng.Intn(730)
		_, err := db.Exec(
			`INSERT INTO user_watch_history (user_id, content_id, watched_at)
			 VALUES ($1, $2, NOW() - ($3 || ' days')::interval)`,
			u, c, daysAgo,
		)
		if err != nil {
			log.Fatalf("insert watch history: %v", err)
		}
		inserted++
	}
	log.Printf("  inserted %d watch history records", n)
}

func weightedChoice(rng *rand.Rand, items []string, weights []float64) string {
	total := 0.0
	for _, w := range weights {
		total += w
	}
	r := rng.Float64() * total
	for i, w := range weights {
		r -= w
		if r <= 0 {
			return items[i]
		}
	}
	return items[len(items)-1]
}

func capitalize(s string) string {
	if len(s) == 0 {
		return s
	}
	return string(s[0]-32) + s[1:]
}
