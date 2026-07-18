package v1

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"alphahunter/global"
	"alphahunter/service"
)

// Scheduler-config CRUD handlers (Phase G14.1).
//
// Routes are always mounted in router.go. When
// global.AH_SCHED_CFG_SVC is nil, handlers return 503:
//
//	GET    /api/v1/system/scheduler/jobs        — list all jobs
//	POST   /api/v1/system/scheduler/jobs        — create a new job
//	GET    /api/v1/system/scheduler/jobs/:name  — fetch one job
//	PUT    /api/v1/system/scheduler/jobs/:name  — update spec / enabled / description
//	DELETE /api/v1/system/scheduler/jobs/:name  — remove a job
//
// These sit next to the existing GET /api/v1/system/scheduler
// (live snapshot) and POST /api/v1/system/scheduler/run (manual
// trigger) endpoints; the older endpoints stay untouched for
// backward compatibility.
//
// All handlers share the same error shape ({"error": "..."}) via
// writeError / writeServiceError, matching the rest of the API.

// ListSchedulerJobsHandler GET /api/v1/system/scheduler/jobs.
//
// Returns every persisted job (enabled + disabled) with its live
// cron state (next/prev run + is-registered). Sorted by name.
func ListSchedulerJobsHandler(c *gin.Context) {
	svc := mustSchedulerConfigSvc(c)
	if svc == nil {
		return
	}
	rows, err := svc.List(c.Request.Context())
	if err != nil {
		writeServiceError(c, "SchedulerConfig.List", err)
		return
	}
	c.JSON(http.StatusOK, rows)
}

// CreateSchedulerJobHandler POST /api/v1/system/scheduler/jobs.
//
// Body: service.CreateJobRequest. 201 on success; 400 on unknown
// name / bad spec; 409 on duplicate name (unique index).
func CreateSchedulerJobHandler(c *gin.Context) {
	svc := mustSchedulerConfigSvc(c)
	if svc == nil {
		return
	}
	var req service.CreateJobRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest,
			errors.New("invalid json body: "+err.Error()))
		return
	}
	dto, err := svc.Create(c.Request.Context(), req)
	if err != nil {
		writeServiceError(c, "SchedulerConfig.Create", err)
		return
	}
	c.JSON(http.StatusCreated, dto)
}

// GetSchedulerJobHandler GET /api/v1/system/scheduler/jobs/:name.
//
// 404 when no such row.
func GetSchedulerJobHandler(c *gin.Context) {
	svc := mustSchedulerConfigSvc(c)
	if svc == nil {
		return
	}
	name := c.Param("name")
	dto, err := svc.Get(c.Request.Context(), name)
	if err != nil {
		writeServiceError(c, "SchedulerConfig.Get", err)
		return
	}
	c.JSON(http.StatusOK, dto)
}

// UpdateSchedulerJobHandler PUT /api/v1/system/scheduler/jobs/:name.
//
// Body: service.UpdateJobRequest. All fields are pointers so
// "absent" == "don't change". Re-registers with the live cron
// immediately when spec / enabled changes.
func UpdateSchedulerJobHandler(c *gin.Context) {
	svc := mustSchedulerConfigSvc(c)
	if svc == nil {
		return
	}
	name := c.Param("name")
	var req service.UpdateJobRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest,
			errors.New("invalid json body: "+err.Error()))
		return
	}
	dto, err := svc.Update(c.Request.Context(), name, req)
	if err != nil {
		writeServiceError(c, "SchedulerConfig.Update", err)
		return
	}
	c.JSON(http.StatusOK, dto)
}

// DeleteSchedulerJobHandler DELETE /api/v1/system/scheduler/jobs/:name.
//
// Hard delete. Also unregisters from the live cron so the job
// stops firing immediately. 404 when the row didn't exist.
func DeleteSchedulerJobHandler(c *gin.Context) {
	svc := mustSchedulerConfigSvc(c)
	if svc == nil {
		return
	}
	name := c.Param("name")
	if err := svc.Delete(c.Request.Context(), name); err != nil {
		writeServiceError(c, "SchedulerConfig.Delete", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": name})
}

// mustSchedulerConfigSvc returns the global SchedulerConfigService
// or writes a 503 when it's nil. Mirrors the mustFinancialSvc
// pattern in financial.go.
func mustSchedulerConfigSvc(c *gin.Context) *service.SchedulerConfigService {
	if global.AH_SCHED_CFG_SVC == nil {
		writeError(c, http.StatusServiceUnavailable,
			errors.New("scheduler config service not initialized (check db wiring)"))
		return nil
	}
	return global.AH_SCHED_CFG_SVC
}
