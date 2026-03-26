# Recommendation Service (Go)

ระบบแนะนำคอนเทนต์สำหรับผู้ใช้แต่ละคน โดยอิงจากประวัติการรับชมและความนิยมของคอนเทนต์

---

## สารบัญ

1. [Setup Instructions](#1-setup-instructions)
2. [Architecture Overview](#2-architecture-overview)
3. [Data Flow](#3-data-flow)
4. [API Reference](#4-api-reference)
5. [Database Design](#5-database-design)
6. [Design Decisions](#6-design-decisions)
7. [Performance Testing](#7-performance-testing)
8. [Trade-offs and Future Improvements](#8-trade-offs-and-future-improvements)

---

## 1. Setup Instructions

### Prerequisites

- Docker และ Docker Compose

### วิธีรัน

```bash
# 1. clone โปรเจกต์
git clone <repo-url>
cd go

# 2. รันทั้งระบบ (app + postgres + redis) ด้วยคำสั่งเดียว
docker-compose up --build
```

ระบบจะ auto:
- build Go binary
- รัน PostgreSQL 15 และ Redis 7
- รัน database migrations
- เปิด server ที่ port **8080**

### รัน Seed Script (ใส่ข้อมูลทดสอบ)

```bash
# หลังจาก docker-compose up แล้ว
docker-compose exec app ./seeder
```

### ตรวจสอบว่าระบบทำงาน

```bash
curl http://localhost:8080/health
# {"status":"ok"}

curl "http://localhost:8080/users/1/recommendations?limit=5"

curl "http://localhost:8080/recommendations/batch?page=1&limit=10"
```

### รัน Performance Tests

```bash
# ติดตั้ง k6 (macOS)
brew install k6

k6 run tests/k6/single_user_load.js
k6 run tests/k6/batch_stress.js
k6 run tests/k6/cache_effectiveness.js
```

---

## 2. Architecture Overview

```
┌──────────────────────────────────┐
│          Client (HTTP)           │
└─────────────────┬────────────────┘
                  │
┌─────────────────▼────────────────┐
│          Handler Layer           │
│   (HTTP, validation, response)   │
└─────────────────┬────────────────┘
                  │
┌─────────────────▼────────────────┐
│          Service Layer           │
│  (business logic, orchestration) │
└────────┬────────────────┬────────┘
         │                │
┌────────▼────────┐ ┌─────▼───────┐
│   Repository    │ │Model Client │
│  (DB queries)   │ │  (Scoring)  │
└────────┬────────┘ └─────────────┘
         │
┌────────▼────────────────────────┐
│      PostgreSQL + Redis         │
└─────────────────────────────────┘
```

### หน้าที่แต่ละ Layer

| Layer | ไฟล์ | หน้าที่ |
|-------|------|---------|
| **Handler** | `internal/handler/recommendation.go` | รับ HTTP, validate input, format JSON response |
| **Service** | `internal/service/recommendation.go` | business logic, orchestrate cache + db + model |
| **Repository** | `internal/repository/*.go` | SQL queries เท่านั้น ไม่มี business logic |
| **Model Client** | `internal/model/scorer.go` | คำนวณคะแนน recommendation |
| **Cache** | `internal/cache/cache.go` | get/set/invalidate Redis |

### โครงสร้างไฟล์

```
go/
├── cmd/server/main.go            # entry point — wire ทุก layer
├── internal/
│   ├── config/config.go          # อ่าน environment variables
│   ├── database/
│   │   ├── postgres.go           # connect + run migrations
│   │   └── redis.go              # connect redis
│   ├── repository/
│   │   ├── types.go              # structs: User, Content, WatchHistory
│   │   ├── user.go               # GetByID, GetPaginated
│   │   ├── content.go            # GetUnwatchedByUserID, GetUnwatchedBulk
│   │   └── watch_history.go      # GetByUserID, GetBulkByUserIDs
│   ├── model/scorer.go           # scoring algorithm
│   ├── cache/cache.go            # Redis wrapper
│   ├── service/
│   │   ├── recommendation.go     # GetForUser, GetBatch
│   │   └── errors.go
│   └── handler/recommendation.go # HTTP handlers
├── migrations/
│   ├── 001_create_tables.up.sql
│   └── 001_create_tables.down.sql
├── seed/seed.go                  # deterministic data seeding
├── tests/k6/
│   ├── single_user_load.js
│   ├── batch_stress.js
│   └── cache_effectiveness.js
├── docker-compose.yml
└── Dockerfile
```

---

## 3. Data Flow

### Single User Request

```
GET /users/{id}/recommendations?limit=10
        │
        ▼
  [Handler] validate user_id, limit
        │
        ▼
  [Service] ตรวจสอบ Redis cache (key: rec:user:{id}:limit:{n})
        │
   ┌────┴────┐
 HIT        MISS
   │           │
   ▼           ▼
return      [Repository] GetByID → ตรวจสอบ user มีอยู่ไหม
cached           │
                 ▼
           [Repository] GetByUserID → watch history + genres
                 │
                 ▼
           [Repository] GetUnwatchedByUserID → top 100 candidates
                 │
                 ▼
           [Model] Generate → คำนวณ score, sort DESC, top N
                 │
                 ▼
           [Cache] Set → บันทึก Redis TTL 10 นาที
                 │
                 ▼
           return JSON response
```

### Batch Request

```
GET /recommendations/batch?page=1&limit=20
        │
        ▼
  [Service] GetPaginated → ดึง user list
        │
        ▼
  [Repository] GetBulkByUserIDs → watch history ทุก user (1 query)
        │
        ▼
  [Repository] GetUnwatchedBulk → candidates ทุก user (2 queries)
        │
        ▼
  Worker Pool (10 goroutines) — แต่ละ goroutine รับ 1 user
  ┌─────┬─────┬─────┐
user1  user2  user3  ...   ← ทำพร้อมกัน, timeout 5s ต่อคน
  └─────┴──┬──┘
           ▼
  รวมผล → user fail → status:"failed" ไม่หยุด batch
           │
           ▼
  return JSON + summary (success_count, failed_count, processing_time_ms)
```

---

## 4. API Reference

### `GET /users/{user_id}/recommendations`

| Parameter | Type | Required | Default | Max |
|-----------|------|----------|---------|-----|
| user_id (path) | integer | ✅ | — | — |
| limit (query) | integer | ❌ | 10 | 50 |

**Response 200**
```json
{
  "user_id": 1,
  "recommendations": [
    {
      "content_id": 16,
      "title": "Sci-fi Title 16",
      "genre": "sci-fi",
      "popularity_score": 0.987,
      "score": 0.631
    }
  ],
  "metadata": {
    "cache_hit": false,
    "generated_at": "2026-03-25T04:34:55Z",
    "total_count": 10
  }
}
```

**Error Responses**

| Status | error | กรณี |
|--------|-------|------|
| 400 | `invalid_parameter` | user_id หรือ limit ไม่ถูกต้อง |
| 404 | `user_not_found` | ไม่พบ user |
| 500 | `internal_error` | ข้อผิดพลาดภายใน |
| 503 | `model_unavailable` | model inference ล้มเหลว |

---

### `GET /recommendations/batch`

| Parameter | Type | Required | Default | Min | Max |
|-----------|------|----------|---------|-----|-----|
| page (query) | integer | ❌ | 1 | 1 | — |
| limit (query) | integer | ❌ | 20 | 1 | 100 |

**Response 200**
```json
{
  "page": 1,
  "limit": 20,
  "total_users": 20,
  "results": [
    {
      "user_id": 1,
      "recommendations": [...],
      "status": "success"
    },
    {
      "user_id": 2,
      "status": "failed",
      "error": "model_inference_timeout",
      "message": "context deadline exceeded"
    }
  ],
  "summary": {
    "success_count": 19,
    "failed_count": 1,
    "processing_time_ms": 57
  },
  "metadata": {
    "generated_at": "2026-03-25T04:36:17Z"
  }
}
```

---

## 5. Database Design

```
users                      content
─────────────────────      ──────────────────────────────
id          BIGSERIAL PK   id             BIGSERIAL PK
age         INT            title          VARCHAR(255)
country     VARCHAR(2)     genre          VARCHAR(50)
subscription_type          popularity_score FLOAT (0-1)
created_at  TIMESTAMP      created_at     TIMESTAMP

              user_watch_history
              ──────────────────────
              id          BIGSERIAL PK
              user_id  ──→ users.id
              content_id → content.id
              watched_at  TIMESTAMP
```

### Index Strategy

| Index | เหตุผล |
|-------|--------|
| `idx_watch_history_user (user_id)` | ดึงประวัติของ user คนเดียวเร็วขึ้น |
| `idx_watch_history_composite (user_id, watched_at DESC)` | query ประวัติล่าสุดเรียงตามเวลา |
| `idx_content_popularity (popularity_score DESC)` | ดึง top popular content |
| `idx_content_genre (genre)` | filter by genre |

---

## 6. Design Decisions

### ทำไมถึงใช้ Go?
Goroutines เหมาะมากสำหรับ batch processing แบบ concurrent — สร้าง worker pool ได้ง่าย, lightweight, และ performance สูง

### Worker Pool ทำไมถึงใช้ 10 goroutines?
Database connection pool ตั้งที่ 25 connections — ใช้ 10 workers ทำให้เหลือ margin สำหรับ query อื่น ป้องกัน connection exhaustion

### ทำไม Bulk Query แทน N+1?
Batch 20 users ถ้า query แยกทีละคน = 40 queries — ด้วย bulk query เหลือแค่ 2 queries ประหยัด 95%

### TTL 10 นาที เพราะอะไร?
Recommendation ไม่จำเป็นต้อง real-time — 10 นาทีสมดุลระหว่าง cache hit rate สูงและข้อมูลที่ยังสด

### Scoring Algorithm น้ำหนัก?

| Component | น้ำหนัก | เหตุผล |
|-----------|---------|--------|
| Popularity | 40% | สัญญาณที่แข็งแกร่งที่สุดว่า content มีคุณภาพ |
| Genre Match | 35% | personalization หลักของระบบ |
| Recency | 15% | ให้ความสำคัญ content ใหม่บ้าง |
| Noise | 10% | exploration ป้องกัน filter bubble |

### Error Handling Philosophy
- Handler จับ error type และแปลงเป็น HTTP status code ที่ถูกต้อง
- Service ส่งต่อ typed errors (`ErrUserNotFound`, `ErrModelUnavailable`)
- Batch processing ใช้ partial failure — user คนไหน fail ก็ return `status: "failed"` ไม่หยุดทั้ง batch

---

## 7. Performance Testing

### k6 Test Scenarios

| ไฟล์ | สถานการณ์ | Threshold |
|------|----------|-----------|
| `single_user_load.js` | ramp 50→100 rps, hold 1 นาที | p95 < 500ms, error < 5% |
| `batch_stress.js` | concurrent batch, page sizes หลากหลาย | p95 < 3000ms |
| `cache_effectiveness.js` | same users ซ้ำๆ วัด hit rate | p95 < 300ms |

### Expected Results หลัง Seed

- **Single user (cache miss)**: ~40-50ms (model latency 30-50ms)
- **Single user (cache hit)**: < 1ms (จาก Redis โดยตรง)
- **Batch 20 users**: ~60-100ms (concurrent processing)
- **Cache hit rate**: > 80% หลังจาก warm up

---

## 8. Trade-offs and Future Improvements

### ข้อจำกัดปัจจุบัน

| ข้อจำกัด | เหตุผล |
|---------|--------|
| Seed data เล็ก (20 users / 50 content) | เพียงพอสำหรับ demo แต่ production ต้องมากกว่านี้ |
| Model เป็น heuristic simulation | ไม่ใช่ ML จริง แต่โครงสร้างรองรับการเปลี่ยน |
| ไม่มี rate limiting | ควรเพิ่มก่อน production |
| Cache warming ยังไม่มี | ครั้งแรกหลัง deploy จะ miss cache ทั้งหมด |
| Batch ไม่ใช้ cache | แต่ละ user ใน batch ไม่ได้เช็ค Redis ก่อน |

### Proposed Enhancements

1. **Rate Limiting** — เพิ่ม middleware จำกัด request per second ต่อ IP
2. **Cache Warming** — pre-populate cache สำหรับ active users ตอน startup
3. **Batch Cache** — เช็ค cache ก่อนใน batch processing ลด load เพิ่มเติม
4. **Real ML Model** — เชื่อมต่อ model จริงผ่าน gRPC หรือ HTTP แทน heuristic
5. **Metrics** — เพิ่ม Prometheus metrics สำหรับ observability
6. **Pagination Cursor** — เปลี่ยนจาก offset เป็น cursor-based สำหรับ large dataset
