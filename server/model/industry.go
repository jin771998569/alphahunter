package model

import (
	"database/sql"
)

// Industry mirrors the `industry` table — a hierarchical classification
// tree (申万 / 中证 / etc.). `level` is the depth in the tree (1=top),
// `parent_code` references the parent row's `code` (nullable at root).
//
// 5 columns per the Phase 1 alembic migration.
type Industry struct {
	ID         int            `gorm:"column:id;primaryKey;autoIncrement"           json:"id"`
	Code       string         `gorm:"column:code;size:32;uniqueIndex;not null"     json:"code"`
	Name       string         `gorm:"column:name;size:64;not null"                  json:"name"`
	Level      int16          `gorm:"column:level;not null;index"                   json:"level"`
	ParentCode sql.NullString `gorm:"column:parent_code;size:32;index"              json:"parent_code,omitempty"`
}

func (Industry) TableName() string { return "industry" }