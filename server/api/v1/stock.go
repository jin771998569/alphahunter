package v1

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/model"
)

// StockCountResponse is the payload of GET /api/v1/stock/count.
type StockCountResponse struct {
	Count int64 `json:"count"`
}

// StockCountHandler returns the row count of the stock table.
//
// Useful as a smoke test that GORM is wired correctly. Will be replaced
// in Phase G1 with proper list / detail endpoints backed by the
// service/ layer.
func StockCountHandler(c *gin.Context) {
	var count int64
	if err := global.AH_DB.Model(&model.Stock{}).Count(&count).Error; err != nil {
		global.AH_LOG.Error("stock count failed", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, StockCountResponse{Count: count})
}