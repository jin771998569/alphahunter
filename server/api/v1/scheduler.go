package v1

import (
	"context"
	"errors"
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
//
//	set, otherwise config-derived placeholders)
//
// sources     — primary + fallback data-source health (best-effort,
//
//	500ms timeout)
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
			rep.Primary: {Name: rep.Primary, OK: rep.PrimaryOK, Err: rep.PrimaryErr},
		}
		for _, f := range rep.Fallback {
			resp.Sources[f.Name] = SourceHealth{Name: f.Name, OK: f.OK, Err: f.Err}
		}
	}

	c.JSON(http.StatusOK, resp)
}

// RunJobRequest is the body of POST /system/scheduler/run.
type RunJobRequest struct {
	Job string `json:"job"` // job name (must match a registered job)
}

// RunJobHandler serves POST /api/v1/system/scheduler/run.
//
// Fires a registered job synchronously on the calling goroutine and
// returns its final status. The job must already be registered via
// config.scheduler.jobs[]. Disabled / unknown jobs return 400.
//
// Useful for:
//   - ops dashboards that want to trigger a sync on demand
//   - dev / smoke tests that don't want to wait for the cron tick
//   - one-shot recovery after a failed scheduled run
//
// Returns 503 when the scheduler wasn't wired at boot (e.g., config
// scheduler.enabled: false).
func RunJobHandler(c *gin.Context) {
	if global.AH_SCHED == nil {
		writeError(c, http.StatusServiceUnavailable,
			errors.New("scheduler not initialized (config.scheduler.enabled=false?)"))
		return
	}
	var req RunJobRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest,
			errors.New("invalid json body: "+err.Error()))
		return
	}
	if req.Job == "" {
		writeError(c, http.StatusBadRequest, errors.New("job name required"))
		return
	}
	ran := global.AH_SCHED.Run(req.Job)
	if !ran {
		writeError(c, http.StatusBadRequest,
			errors.New("unknown or disabled job: "+req.Job))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"job":      req.Job,
		"ran":      true,
		"ran_at":   time.Now().Format(time.RFC3339),
		"prev_run": global.AH_SCHED.PrevRun(req.Job),
	})
}
