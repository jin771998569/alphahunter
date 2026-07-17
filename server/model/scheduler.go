package model

import "time"

// SchedulerJob is one persisted cron job entry (Phase G14.1).
//
// Until now job config lived in config.yaml's scheduler.jobs[] and
// could only be changed via a backend restart. G14.1 promotes
// scheduler_jobs to the source of truth: yaml is read once on boot
// to seed an empty table, after that all CRUD happens here so the
// admin page can edit spec / toggle enabled without touching the
// binary or restarting.
//
// name is the natural key — maps 1:1 to the function the
// scheduler will execute (the function is wired at boot in
// initialize/scheduler_manager.go from a static name -> fn table).
// We can't add brand-new job types via the UI; only the predefined
// names (stock_list_sync / kline_sync / quote_sync / etc.) can be
// enabled / disabled / re-scheduled.
//
// spec is always 6-field (sec min hour dom mon dow); yaml's
// 5-field entries are auto-promoted on seed (prepend "0 " so
// second=0 -> fire on the minute boundary, never per-second).
type SchedulerJob struct {
	ID          uint64    `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	Name        string    `gorm:"column:name;size:64;uniqueIndex;not null" json:"name"`
	Spec        string    `gorm:"column:spec;size:128;not null"        json:"spec"`
	Enabled     bool      `gorm:"column:enabled;not null;default:1"    json:"enabled"`
	Description string    `gorm:"column:description;size:255"           json:"description,omitempty"`
	CreatedAt   time.Time `gorm:"column:created_at;autoCreateTime"      json:"created_at"`
	UpdatedAt   time.Time `gorm:"column:updated_at;autoUpdateTime"      json:"updated_at"`
}

func (SchedulerJob) TableName() string { return "scheduler_jobs" }
