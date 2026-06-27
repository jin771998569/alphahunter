// Package middleware contains Gin middleware factories.
//
// All factories return gin.HandlerFunc. Naming convention: <Name>()
// returns the configured middleware so it composes cleanly in router/.
package middleware

import (
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"

	"alphahunter/global"
)

// Cors returns a CORS middleware configured from config.
//
// Behavior:
//   - Reads AllowOrigins from global.AH_CONFIG.Server.CORSOrigins.
//   - If empty, falls back to localhost dev origins (5173/5174).
//   - Standard methods + headers including Authorization for JWT.
//   - AllowCredentials enabled so cookies / auth headers flow.
func Cors() gin.HandlerFunc {
	cfg := cors.Config{
		AllowMethods: []string{
			"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD",
		},
		AllowHeaders: []string{
			"Origin", "Content-Length", "Content-Type", "Authorization",
			"X-Requested-With", "X-Request-ID",
		},
		ExposeHeaders:    []string{"Content-Length", "X-Request-ID"},
		AllowCredentials: true,
		MaxAge:           12 * time.Hour,
	}

	origins := global.AH_CONFIG.Server.CORSOrigins
	if len(origins) == 0 {
		origins = []string{
			"http://localhost:5173",
			"http://localhost:5174",
			"http://127.0.0.1:5173",
			"http://127.0.0.1:5174",
		}
	}
	cfg.AllowOrigins = origins

	return cors.New(cfg)
}