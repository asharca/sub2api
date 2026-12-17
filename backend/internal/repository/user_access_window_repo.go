package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type userAccessWindowRepository struct {
	sql sqlExecutor
	db  *sql.DB
}

// NewUserAccessWindowRepository 创建用户时段访问控制规则仓储。
func NewUserAccessWindowRepository(sqlDB *sql.DB) service.UserAccessWindowRepository {
	return &userAccessWindowRepository{sql: sqlDB, db: sqlDB}
}

func (r *userAccessWindowRepository) ListByUserID(ctx context.Context, userID int64) ([]service.UserAccessWindow, error) {
	if userID <= 0 {
		return []service.UserAccessWindow{}, nil
	}
	if r == nil || r.sql == nil {
		return nil, fmt.Errorf("user access window repository: database handle is not configured")
	}
	rows, err := r.sql.QueryContext(ctx, `
		SELECT id, user_id, group_id, models, weekdays, start_time, end_time, timezone, enabled, notes, created_at, updated_at
		FROM user_access_windows
		WHERE user_id = $1
		ORDER BY id ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanUserAccessWindows(rows)
}

func (r *userAccessWindowRepository) ListEnabledByUserID(ctx context.Context, userID int64) ([]service.UserAccessWindow, error) {
	if userID <= 0 {
		return []service.UserAccessWindow{}, nil
	}
	if r == nil || r.sql == nil {
		return nil, fmt.Errorf("user access window repository: database handle is not configured")
	}
	rows, err := r.sql.QueryContext(ctx, `
		SELECT id, user_id, group_id, models, weekdays, start_time, end_time, timezone, enabled, notes, created_at, updated_at
		FROM user_access_windows
		WHERE user_id = $1 AND enabled = TRUE
		ORDER BY id ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanUserAccessWindows(rows)
}

func (r *userAccessWindowRepository) ReplaceByUserID(ctx context.Context, userID int64, windows []service.UserAccessWindow) ([]service.UserAccessWindow, error) {
	if userID <= 0 {
		return nil, fmt.Errorf("user access window repository: invalid user_id %d", userID)
	}
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("user access window repository: database handle is not configured")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM user_access_windows WHERE user_id = $1`, userID); err != nil {
		return nil, err
	}

	result := make([]service.UserAccessWindow, 0, len(windows))
	now := time.Now().UTC()
	for _, w := range windows {
		models := w.Models
		if models == nil {
			models = []string{}
		}
		weekdays := w.Weekdays
		if weekdays == nil {
			weekdays = []int{}
		}
		modelsJSON, err := json.Marshal(models)
		if err != nil {
			return nil, fmt.Errorf("marshal models: %w", err)
		}
		weekdaysJSON, err := json.Marshal(weekdays)
		if err != nil {
			return nil, fmt.Errorf("marshal weekdays: %w", err)
		}
		var groupID sql.NullInt64
		if w.GroupID != nil {
			groupID = sql.NullInt64{Int64: *w.GroupID, Valid: true}
		}

		saved := service.UserAccessWindow{
			UserID:    userID,
			Models:    append([]string{}, models...),
			Weekdays:  append([]int{}, weekdays...),
			StartTime: w.StartTime,
			EndTime:   w.EndTime,
			Timezone:  w.Timezone,
			Enabled:   w.Enabled,
			Notes:     w.Notes,
		}
		if w.GroupID != nil {
			gid := *w.GroupID
			saved.GroupID = &gid
		}

		if err := tx.QueryRowContext(ctx, `
			INSERT INTO user_access_windows (
				user_id, group_id, models, weekdays, start_time, end_time, timezone, enabled, notes, created_at, updated_at
			)
			VALUES ($1, $2, $3::jsonb, $4::jsonb, $5, $6, $7, $8, $9, $10, $10)
			RETURNING id, created_at, updated_at
		`, userID, groupID, string(modelsJSON), string(weekdaysJSON), w.StartTime, w.EndTime, w.Timezone, w.Enabled, w.Notes, now).Scan(
			&saved.ID,
			&saved.CreatedAt,
			&saved.UpdatedAt,
		); err != nil {
			return nil, err
		}
		result = append(result, saved)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}

func scanUserAccessWindows(rows *sql.Rows) ([]service.UserAccessWindow, error) {
	result := make([]service.UserAccessWindow, 0)
	for rows.Next() {
		var (
			item        service.UserAccessWindow
			groupID     sql.NullInt64
			modelsRaw   []byte
			weekdaysRaw []byte
		)
		if err := rows.Scan(
			&item.ID,
			&item.UserID,
			&groupID,
			&modelsRaw,
			&weekdaysRaw,
			&item.StartTime,
			&item.EndTime,
			&item.Timezone,
			&item.Enabled,
			&item.Notes,
			&item.CreatedAt,
			&item.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if groupID.Valid {
			gid := groupID.Int64
			item.GroupID = &gid
		}
		models := []string{}
		if len(modelsRaw) > 0 {
			if err := json.Unmarshal(modelsRaw, &models); err != nil {
				return nil, fmt.Errorf("unmarshal user_access_windows.models: %w", err)
			}
			if models == nil {
				models = []string{}
			}
		}
		weekdays := []int{}
		if len(weekdaysRaw) > 0 {
			if err := json.Unmarshal(weekdaysRaw, &weekdays); err != nil {
				return nil, fmt.Errorf("unmarshal user_access_windows.weekdays: %w", err)
			}
			if weekdays == nil {
				weekdays = []int{}
			}
		}
		item.Models = models
		item.Weekdays = weekdays
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
