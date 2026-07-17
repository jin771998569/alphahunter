package initialize

import (
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/core"
	"alphahunter/global"
	"alphahunter/jobs"
	"alphahunter/model"
)

// registerAllFromDB reads every scheduler_jobs row and registers
// the live cron entry for each enabled job. Called once at boot
// after seedSchedulerJobsIfEmpty — so the live cron always
// reflects whatever is in the DB at the moment the process
// starts.
//
// The name -> function mapping is via jobs.ResolveJobFunc, so
// this is the single place that wires job functions to cron
// entries. Both the boot path and service.SchedulerConfigService
// go through it.
func registerAllFromDB(
	sched *core.Scheduler,
	db *gorm.DB,
	deps jobs.DispatchDeps,
	lock *jobs.RedisJobLock,
	lockTTL time.Duration,
) {
	if sched == nil {
		return
	}
	if db == nil {
		global.AH_LOG.Warn("registerAllFromDB: db nil, scheduler empty")
		return
	}
	var rows []model.SchedulerJob
	if err := db.Find(&rows).Error; err != nil {
		global.AH_LOG.Error("registerAllFromDB: query failed",
			zap.Error(err),
		)
		return
	}
	for _, row := range rows {
		if !row.Enabled {
			global.AH_LOG.Info("job disabled, skipping registration",
				zap.String("name", row.Name),
			)
			continue
		}
		fn, ok := jobs.ResolveJobFunc(row.Name, deps, lock, lockTTL)
		if !ok {
			global.AH_LOG.Warn("registerAllFromDB: no func for job, skipping",
				zap.String("name", row.Name),
			)
			continue
		}
		if err := sched.Register(row.Name, row.Spec, fn); err != nil {
			global.AH_LOG.Error("registerAllFromDB: register failed",
				zap.String("name", row.Name),
				zap.String("spec", row.Spec),
				zap.Error(err),
			)
		}
	}
}
