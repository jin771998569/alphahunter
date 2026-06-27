package model

import (
	"database/sql"
)

// IndexBasic mirrors the `index_basic` table — a small catalog of
// Chinese stock-market indices (沪深 300 / 中证 500 / etc.).
//
// 9 columns per the Phase 1 alembic migration. Most metadata fields
// are nullable since indices get added/removed over time.
type IndexBasic struct {
	ID        int            `gorm:"column:id;primaryKey;autoIncrement"                  json:"id"`
	TSCode    string         `gorm:"column:ts_code;size:16;uniqueIndex;not null"         json:"ts_code"`
	Name      string         `gorm:"column:name;size:64;not null"                        json:"name"`
	Market    sql.NullString `gorm:"column:market;size:8;index"                          json:"market,omitempty"`
	Publisher sql.NullString `gorm:"column:publisher;size:32"                            json:"publisher,omitempty"`
	Category  sql.NullString `gorm:"column:category;size:32"                             json:"category,omitempty"`
	ListDate  sql.NullTime   `gorm:"column:list_date"                                    json:"list_date,omitempty"`
	IsActive  int            `gorm:"column:is_active;not null;default:1"                 json:"is_active"`
}

func (IndexBasic) TableName() string { return "index_basic" }