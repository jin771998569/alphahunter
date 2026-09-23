// Package model holds GORM entity types.
//
// Each entity mirrors a table in the MySQL `alphahunter` database.
// Naming convention: PascalCase struct, snake_case column tags,
// TableName() returns the actual table name so GORM doesn't pluralize.
//
// Conventions:
//   - Use sql.NullString / sql.NullTime for nullable columns.
//   - Use []byte + serializer:"json" for JSON columns.
//   - Use int (not bool) for tinyint(1) so we can match the alembic
//     migration's TINYINT(1) "is_*" columns directly.
package model

import (
	"database/sql"
	"time"
)

// Stock mirrors the `stock` table.
//
// 13 columns per the Phase 1-10 alembic migration. JSON `extra` is a
// free-form bag for source-specific metadata (e.g. upstream fields not
// modeled explicitly).
type Stock struct {
	ID           int            `gorm:"column:id;primaryKey;autoIncrement"                       json:"id"`
	TSCode       string         `gorm:"column:ts_code;size:16;uniqueIndex;not null"              json:"ts_code"`
	Symbol       string         `gorm:"column:symbol;size:8;not null"                            json:"symbol"`
	Name         string         `gorm:"column:name;size:64;not null"                             json:"name"`
	Industry     sql.NullString `gorm:"column:industry;size:64"                                  json:"industry,omitempty"`
	IndustryCode sql.NullString `gorm:"column:industry_code;size:32;index"                       json:"industry_code,omitempty"`
	Market       string         `gorm:"column:market;size:8;not null;index"                      json:"market"`
	ListDate     sql.NullTime   `gorm:"column:list_date"                                        json:"list_date,omitempty"`
	DelistDate   sql.NullTime   `gorm:"column:delist_date"                                      json:"delist_date,omitempty"`
	IsActive     int            `gorm:"column:is_active;not null;default:1"                      json:"is_active"`
	Extra        []byte         `gorm:"column:extra;type:json;serializer:json"                   json:"extra,omitempty"`
	CreatedAt    time.Time      `gorm:"column:created_at;autoCreateTime"                         json:"created_at"`
	UpdatedAt    time.Time      `gorm:"column:updated_at;autoUpdateTime"                         json:"updated_at"`
}

// TableName overrides GORM's pluralization.
func (Stock) TableName() string { return "stock" }
