package initialize

import (
	"github.com/gin-gonic/gin"

	"alphahunter/router"
)

// InitRouter builds and returns the Gin engine. Called after config /
// logger / db / redis are initialized so middleware and handlers can
// read global state safely.
func InitRouter() *gin.Engine {
	return router.InitRouter()
}