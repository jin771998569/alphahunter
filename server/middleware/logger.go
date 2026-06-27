package middleware

import (
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"alphahunter/global"
)

// ZapLogger logs each HTTP request via the global Zap logger.
//
// Status-based log level:
//   - 5xx → Error
//   - 4xx → Warn
//   - other → Info
//
// Fields are structured so they can be filtered downstream.
func ZapLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path
		query := c.Request.URL.RawQuery

		c.Next()

		latency := time.Since(start)
		status := c.Writer.Status()

		fields := []zap.Field{
			zap.Int("status", status),
			zap.String("method", c.Request.Method),
			zap.String("path", path),
			zap.String("query", query),
			zap.String("ip", c.ClientIP()),
			zap.String("ua", c.Request.UserAgent()),
			zap.Duration("latency", latency),
			zap.Int("size", c.Writer.Size()),
		}
		if len(c.Errors) > 0 {
			fields = append(fields, zap.String("errors", c.Errors.String()))
		}

		switch {
		case status >= 500:
			global.AH_LOG.Error("http", fields...)
		case status >= 400:
			global.AH_LOG.Warn("http", fields...)
		default:
			global.AH_LOG.Info("http", fields...)
		}
	}
}