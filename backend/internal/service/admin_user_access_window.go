package service

import (
	"context"
	"errors"
	"fmt"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// SetUserAccessWindowRepository 注入用户时段访问控制仓储。
// 通过 Wire provider 在构造后设置，避免改动 NewAdminService 签名影响现有调用点。
func (s *adminServiceImpl) SetUserAccessWindowRepository(repo UserAccessWindowRepository) {
	s.userAccessWindowRepo = repo
}

func (s *adminServiceImpl) GetUserAccessWindows(ctx context.Context, userID int64) ([]UserAccessWindow, error) {
	if s.userAccessWindowRepo == nil {
		return nil, infraerrors.ServiceUnavailable("USER_ACCESS_WINDOWS_UNAVAILABLE", "user access window repository is not configured")
	}
	if _, err := s.userRepo.GetByID(ctx, userID); err != nil {
		return nil, err
	}
	windows, err := s.userAccessWindowRepo.ListByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if windows == nil {
		return []UserAccessWindow{}, nil
	}
	return windows, nil
}

func (s *adminServiceImpl) UpdateUserAccessWindows(ctx context.Context, userID int64, inputs []UserAccessWindowInput) ([]UserAccessWindow, error) {
	if s.userAccessWindowRepo == nil {
		return nil, infraerrors.ServiceUnavailable("USER_ACCESS_WINDOWS_UNAVAILABLE", "user access window repository is not configured")
	}
	if _, err := s.userRepo.GetByID(ctx, userID); err != nil {
		return nil, err
	}
	normalized, err := NormalizeUserAccessWindows(inputs)
	if err != nil {
		return nil, err
	}
	if s.groupRepo != nil {
		checkedGroups := make(map[int64]struct{})
		for _, w := range normalized {
			if w.GroupID == nil {
				continue
			}
			gid := *w.GroupID
			if _, seen := checkedGroups[gid]; seen {
				continue
			}
			checkedGroups[gid] = struct{}{}
			if _, err := s.groupRepo.GetByIDLite(ctx, gid); err != nil {
				if errors.Is(err, ErrGroupNotFound) {
					return nil, infraerrors.BadRequest("GROUP_NOT_FOUND", fmt.Sprintf("group %d does not exist", gid))
				}
				return nil, fmt.Errorf("get group %d: %w", gid, err)
			}
		}
	}
	saved, err := s.userAccessWindowRepo.ReplaceByUserID(ctx, userID, normalized)
	if err != nil {
		return nil, err
	}
	if s.authCacheInvalidator != nil {
		s.authCacheInvalidator.InvalidateAuthCacheByUserID(ctx, userID)
	}
	if saved == nil {
		return []UserAccessWindow{}, nil
	}
	return saved, nil
}
