package v1

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"alphahunter/core"
	"alphahunter/global"
)

// SchedulerResponse is the payload of GET /api/v1/system/scheduler.
//
// enabled     — mirrors config.scheduler.enabled
// jobs        — registered jobs (live snapshot if global.AH_SCHED is
//               set, otherwise config-derived placeholders)
// sources     — primary + fallback data-source health (best-effort,
//               500ms timeout)
type SchedulerResponse struct {
	Enabled bool                    `json:"enabled"`
	Jobs    []core.JobSnapshot      `json:"jobs"`
	Sources map[string]SourceHealth `json:"sources,omitempty"`
}

// SourceHealth is one entry in the source health map.
type SourceHealth struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Err  string `json:"error,omitempty"`
}

// SchedulerHandler returns the current state of the scheduler and the
// data-source layer.
//
// Designed for ops dashboards:
//   - which jobs are registered
//   - when each will next fire (live, if scheduler is wired)
//   - whether data sources are reachable
func SchedulerHandler(c *gin.Context) {
	resp := SchedulerResponse{
		Enabled: global.AH_CONFIG.Scheduler.Enabled,
		Jobs:    []core.JobSnapshot{},
	}

	// Prefer live snapshot if a scheduler was built.
	if global.AH_SCHED != nil {
		resp.Jobs = global.AH_SCHED.Snapshot()
	} else {
		// Fallback: show registered jobs from config (without NextRun).
		for _, j := range global.AH_CONFIG.Scheduler.Jobs {
			if !j.Enabled {
				continue
			}
			resp.Jobs = append(resp.Jobs, core.JobSnapshot{
				Name: j.Name,
				Spec: j.Spec,
			})
		}
	}

	// Source health (best-effort, 500ms timeout).
	if global.AH_SOURCE_MGR != nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 500*time.Millisecond)
		defer cancel()
		rep := global.AH_SOURCE_MGR.HealthReport(ctx)
		resp.Sources = map[string]SourceHealth{
			rep.Primary: {Name: rep.Primary, OK: true},
		}
		for _, f := range rep.Fallback {
			resp.Sources[f.Name] = SourceHealth{Name: f.Name, OK: f.OK, Err: f.Err}
		}
	}

	c.JSON(http.StatusOK, resp)
}