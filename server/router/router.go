// Package router builds the Gin engine and registers all routes.
//
// Keep this file thin: route registration only, no business logic.
// New routes go here as features are added.
package router

import (
	"github.com/gin-gonic/gin"

	"alphahunter/api/v1"
	"alphahunter/global"
	"alphahunter/middleware"
)

// InitRouter builds the Gin engine with middleware + routes.
//
// Middleware order matters:
//   1. ZapLogger  — captures status / latency after handler runs
//   2. Recovery   — catches panics in handlers
//   3. Cors       — handles preflight + adds CORS headers
func InitRouter() *gin.Engine {
	gin.SetMode(global.AH_CONFIG.Server.Mode)

	r := gin.New()
	r.Use(middleware.ZapLogger(), gin.Recovery(), middleware.Cors())

	// Health (no /api prefix — k8s probe convention)
	r.GET("/health", v1.HealthHandler)

	// API v1 group
	apiV1 := r.Group("/api/v1")
	{
		apiV1.GET("/stock/count", v1.StockCountHandler)
		apiV1.GET("/system/scheduler", v1.SchedulerHandler)
	}

	return r
}