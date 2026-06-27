// Package v1 contains the v1 HTTP handlers.
//
// Convention: every handler returns a JSON response with a consistent
// shape. Errors include an `error` field with a human-readable message.
// Successful responses include the payload directly.
package v1

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"alphahunter/global"
)

// HealthResponse is the payload of GET /health.
//
// Status semantics:
//   - "ok"        — DB up, Redis up or down (Redis is soft dep)
//   - "degraded"  — DB unreachable (should not happen at runtime since
//                    boot would have panicked)
type HealthResponse struct {
	Status    string    `json:"status"`
	DB        string    `json:"db"`
	Redis     string    `json:"redis"`
	Version   string    `json:"version"`
	Timestamp time.Time `json:"timestamp"`
}

// HealthHandler pings DB and Redis with a 2-second timeout and returns
// the combined status. Mounted at /health (no /api prefix) per k8s
// probe convention.
func HealthHandler(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()

	resp := HealthResponse{
		Status:    "ok",
		Version:   "dev",
		Timestamp: time.Now(),
	}

	// DB (hard dependency — failure here means boot should have failed)
	if sqlDB, err := global.AH_DB.DB(); err != nil {
		resp.DB = "down"
		resp.Status = "degraded"
		global.AH_LOG.Error("health: db handle missing", zap.Error(err))
	} else if err := sqlDB.PingContext(ctx); err != nil {
		resp.DB = "down"
		resp.Status = "degraded"
		global.AH_LOG.Warn("health: db ping failed", zap.Error(err))
	} else {
		resp.DB = "ok"
	}

	// Redis (soft dependency — keep status="ok" if only Redis is down)
	if global.AH_REDIS != nil {
		if err := global.AH_REDIS.Ping(ctx).Err(); err != nil {
			resp.Redis = "down"
		} else {
			resp.Redis = "ok"
		}
	} else {
		resp.Redis = "down"
	}

	code := http.StatusOK
	if resp.Status == "degraded" {
		code = http.StatusServiceUnavailable
	}
	c.JSON(code, resp)
}