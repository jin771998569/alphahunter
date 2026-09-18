package v1

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"alphahunter/facts"
	"alphahunter/service"
)

// MarketFactsHandler exposes read-only, provenance-aware fact queries.
type MarketFactsHandler struct {
	svc *service.MarketFactsService
}

func NewMarketFactsHandler(svc *service.MarketFactsService) *MarketFactsHandler {
	return &MarketFactsHandler{svc: svc}
}

func (h *MarketFactsHandler) GetLatest(c *gin.Context) {
	query, err := parseFactQuery(c, true)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	fact, err := h.svc.GetLatestFact(c.Request.Context(), query)
	if err != nil {
		writeServiceError(c, "MarketFacts.Latest", err)
		return
	}
	c.JSON(http.StatusOK, fact)
}

func (h *MarketFactsHandler) GetHistory(c *gin.Context) {
	query, err := parseFactQuery(c, true)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	items, err := h.svc.GetFactHistory(c.Request.Context(), query)
	if err != nil {
		writeServiceError(c, "MarketFacts.History", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "count": len(items)})
}

func (h *MarketFactsHandler) GetConflicts(c *gin.Context) {
	query, err := parseFactQuery(c, false)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	items, err := h.svc.GetConflicts(c.Request.Context(), query)
	if err != nil {
		writeServiceError(c, "MarketFacts.Conflicts", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "count": len(items)})
}

func parseFactQuery(c *gin.Context, requireMetric bool) (facts.FactQuery, error) {
	query := facts.FactQuery{
		SubjectType: facts.SubjectType(strings.TrimSpace(c.Query("subject_type"))),
		SubjectID:   strings.TrimSpace(c.Query("subject_id")),
		Metric:      strings.TrimSpace(c.Query("metric")),
	}
	if query.SubjectID == "" {
		return facts.FactQuery{}, service.Wrap("MarketFacts:subject-id", service.ErrBadRequest)
	}
	if requireMetric && query.Metric == "" {
		return facts.FactQuery{}, service.Wrap("MarketFacts:metric", service.ErrBadRequest)
	}
	for _, key := range []string{"as_of", "start", "end"} {
		raw := strings.TrimSpace(c.Query(key))
		if raw == "" {
			continue
		}
		value, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return facts.FactQuery{}, service.Wrap("MarketFacts:"+key, service.ErrBadRequest)
		}
		switch key {
		case "as_of":
			query.AsOf = value
		case "start":
			query.Start = value
		case "end":
			query.End = value
		}
	}
	return query, nil
}
