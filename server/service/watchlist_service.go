package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"alphahunter/model"
)

// WatchlistService 负责自选股 CRUD。
//
// 关键约束：
//   - 同一个 (user_id, ts_code) 不允许重复（model 已有 uniqueIndex uk_wl_user_code）
//   - 用户只能看 / 改自己的 watchlist（handler 在 user_id middleware 注入后调）
type WatchlistService struct {
	db *gorm.DB
}

func NewWatchlistService(db *gorm.DB) *WatchlistService {
	return &WatchlistService{db: db}
}

// List 取当前用户全部 watchlist 项，按 (group_name, sort_order, id) 排序。
func (s *WatchlistService) List(ctx context.Context, userID int64) ([]model.Watchlist, error) {
	var rows []model.Watchlist
	if err := s.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Order("group_name asc, sort_order asc, id asc").
		Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("List:%v", err), ErrInternal)
	}
	return rows, nil
}

// AddRequest / AddResult —— 加自选股。
type AddRequest struct {
	TSCode    string
	GroupName string
	Note      string
	SortOrder int
}

type AddResult struct {
	ID int64
}

// Add 加一项到自选股。
//
// 已存在 (user_id, ts_code) 时返回 ErrConflict（让前端去重提示）。
// ts_code 自动大写去空格。
func (s *WatchlistService) Add(ctx context.Context, userID int64, req AddRequest) (*AddResult, error) {
	tsCode := strings.ToUpper(strings.TrimSpace(req.TSCode))
	if tsCode == "" {
		return nil, ErrBadRequest
	}
	group := strings.TrimSpace(req.GroupName)
	if group == "" {
		group = "default"
	}

	row := &model.Watchlist{
		UserID:    userID,
		TSCode:    tsCode,
		GroupName: group,
		SortOrder: req.SortOrder,
	}
	if req.Note != "" {
		note := strings.TrimSpace(req.Note)
		row.Note = &note
	}

	if err := s.db.WithContext(ctx).Create(row).Error; err != nil {
		if isUniqueViolation(err) {
			return nil, ErrConflict
		}
		return nil, Wrap(fmt.Sprintf("Add:%v", err), ErrInternal)
	}
	return &AddResult{ID: row.ID}, nil
}

// Remove 从自选股删除一项（按 id，校验归属避免越权）。
//
// 不存在 / 已删除统一 ErrNotFound（不区分\"id 不存在\"vs\"别人的 id\"
// 减少信息泄露）。
func (s *WatchlistService) Remove(ctx context.Context, userID, id int64) error {
	res := s.db.WithContext(ctx).
		Where("id = ? AND user_id = ?", id, userID).
		Delete(&model.Watchlist{})
	if res.Error != nil {
		return Wrap(fmt.Sprintf("Remove:%v", res.Error), ErrInternal)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateNote 更新自选股 note（按 id，校验归属）。
//
// nil note → 清空。
func (s *WatchlistService) UpdateNote(ctx context.Context, userID, id int64, note *string) error {
	res := s.db.WithContext(ctx).Model(&model.Watchlist{}).
		Where("id = ? AND user_id = ?", id, userID).
		Update("note", note)
	if res.Error != nil {
		return Wrap(fmt.Sprintf("UpdateNote:%v", res.Error), ErrInternal)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// SetGroup 移动一项到新 group（按 id，校验归属）。
func (s *WatchlistService) SetGroup(ctx context.Context, userID, id int64, group string) error {
	group = strings.TrimSpace(group)
	if group == "" {
		return ErrBadRequest
	}
	res := s.db.WithContext(ctx).Model(&model.Watchlist{}).
		Where("id = ? AND user_id = ?", id, userID).
		Update("group_name", group)
	if res.Error != nil {
		return Wrap(fmt.Sprintf("SetGroup:%v", res.Error), ErrInternal)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// AddMany 批量加（前端首次设置时用，重复时 ErrConflict 跳过）。
//
// 返回成功添加的 count。
func (s *WatchlistService) AddMany(ctx context.Context, userID int64, items []AddRequest) (int, error) {
	if len(items) == 0 {
		return 0, nil
	}
	added := 0
	for _, it := range items {
		_, err := s.Add(ctx, userID, it)
		if err == nil {
			added++
		} else if !errors.Is(err, ErrConflict) {
			return added, err
		}
		// ErrConflict 跳过（重复视为 idempotent）
	}
	return added, nil
}
