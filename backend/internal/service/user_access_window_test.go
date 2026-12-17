//go:build unit

package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestNormalizeUserAccessWindows(t *testing.T) {
	t.Run("normalizes defaults, sorting, deduplication and trimming", func(t *testing.T) {
		out, err := NormalizeUserAccessWindows([]UserAccessWindowInput{
			{
				GroupID:   int64Ptr(48),
				Models:    []string{" gpt-6.3-astra ", "GPT-6.3-ASTRA", "", "claude-*"},
				Weekdays:  []int{5, 1, 3, 1},
				StartTime: " 09:00 ",
				EndTime:   "22:00",
				Timezone:  " ",
				Notes:     "  daytime only  ",
			},
			{
				GroupID:   nil,
				Models:    nil,
				Weekdays:  nil,
				StartTime: "22:00",
				EndTime:   "06:00",
				Timezone:  "UTC",
				Enabled:   boolPtr(false),
			},
		})
		require.NoError(t, err)
		require.Len(t, out, 2)

		require.NotNil(t, out[0].GroupID)
		require.Equal(t, int64(48), *out[0].GroupID)
		require.Equal(t, []string{"gpt-6.3-astra", "claude-*"}, out[0].Models)
		require.Equal(t, []int{1, 3, 5}, out[0].Weekdays)
		require.Equal(t, "09:00", out[0].StartTime)
		require.Equal(t, "22:00", out[0].EndTime)
		require.Equal(t, DefaultUserAccessWindowTimezone, out[0].Timezone)
		require.True(t, out[0].Enabled)
		require.Equal(t, "daytime only", out[0].Notes)

		require.Nil(t, out[1].GroupID)
		require.NotNil(t, out[1].Models)
		require.Empty(t, out[1].Models)
		require.NotNil(t, out[1].Weekdays)
		require.Empty(t, out[1].Weekdays)
		require.Equal(t, "UTC", out[1].Timezone)
		require.False(t, out[1].Enabled)
	})

	t.Run("rejects invalid inputs", func(t *testing.T) {
		cases := []struct {
			name string
			in   UserAccessWindowInput
		}{
			{"non-positive group", UserAccessWindowInput{GroupID: int64Ptr(0), StartTime: "09:00", EndTime: "10:00"}},
			{"middle wildcard", UserAccessWindowInput{Models: []string{"gpt-*-astra"}, StartTime: "09:00", EndTime: "10:00"}},
			{"weekday 0", UserAccessWindowInput{Weekdays: []int{0}, StartTime: "09:00", EndTime: "10:00"}},
			{"weekday 8", UserAccessWindowInput{Weekdays: []int{8}, StartTime: "09:00", EndTime: "10:00"}},
			{"bad start format", UserAccessWindowInput{StartTime: "9:00", EndTime: "10:00"}},
			{"bad end hour", UserAccessWindowInput{StartTime: "09:00", EndTime: "24:00"}},
			{"bad end minute", UserAccessWindowInput{StartTime: "09:00", EndTime: "10:60"}},
			{"same start and end", UserAccessWindowInput{StartTime: "09:00", EndTime: "09:00"}},
			{"invalid timezone", UserAccessWindowInput{StartTime: "09:00", EndTime: "10:00", Timezone: "Mars/Olympus"}},
			{"local timezone rejected", UserAccessWindowInput{StartTime: "09:00", EndTime: "10:00", Timezone: "Local"}},
			{"notes too long", UserAccessWindowInput{StartTime: "09:00", EndTime: "10:00", Notes: strings.Repeat("a", maxUserAccessWindowNotesLen+1)}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := NormalizeUserAccessWindows([]UserAccessWindowInput{tc.in})
				require.Error(t, err)
			})
		}

		tooMany := make([]UserAccessWindowInput, maxUserAccessWindowsPerUser+1)
		for i := range tooMany {
			tooMany[i] = UserAccessWindowInput{StartTime: "09:00", EndTime: "10:00"}
		}
		_, err := NormalizeUserAccessWindows(tooMany)
		require.Error(t, err)
	})
}

func mustParseRFC3339(t *testing.T, raw string) time.Time {
	t.Helper()
	ts, err := time.Parse(time.RFC3339, raw)
	require.NoError(t, err)
	return ts
}

func TestEvaluateUserAccessWindows(t *testing.T) {
	t.Run("same day window and half-open boundaries in Asia/Shanghai", func(t *testing.T) {
		rules := []UserAccessWindow{
			{
				GroupID:   int64Ptr(48),
				Models:    []string{"gpt-6.3-*"},
				Weekdays:  []int{1, 2, 3, 4, 5}, // Mon-Fri
				StartTime: "09:00",
				EndTime:   "22:00",
				Timezone:  "Asia/Shanghai",
				Enabled:   true,
			},
		}
		// 2026-12-17 is Thursday.
		allowed, _, _ := EvaluateUserAccessWindows(rules, int64Ptr(48), []string{"gpt-6.3-astra"}, mustParseRFC3339(t, "2026-12-17T08:59:59+08:00"))
		require.False(t, allowed)

		allowed, _, _ = EvaluateUserAccessWindows(rules, int64Ptr(48), []string{"GPT-6.3-ASTRA"}, mustParseRFC3339(t, "2026-12-17T09:00:00+08:00"))
		require.True(t, allowed)

		// Same instant in UTC (13:59 UTC == 21:59 +08:00).
		allowed, _, _ = EvaluateUserAccessWindows(rules, int64Ptr(48), []string{"gpt-6.3-astra"}, mustParseRFC3339(t, "2026-12-17T13:59:00Z"))
		require.True(t, allowed)

		allowed, blocked, _ := EvaluateUserAccessWindows(rules, int64Ptr(48), []string{"gpt-6.3-astra"}, mustParseRFC3339(t, "2026-12-17T22:00:00+08:00"))
		require.False(t, allowed)
		require.Equal(t, "gpt-6.3-astra", blocked)

		// Saturday is excluded.
		allowed, _, _ = EvaluateUserAccessWindows(rules, int64Ptr(48), []string{"gpt-6.3-astra"}, mustParseRFC3339(t, "2026-12-19T12:00:00+08:00"))
		require.False(t, allowed)

		// Different model or different group has no applicable rule -> allowed.
		allowed, _, _ = EvaluateUserAccessWindows(rules, int64Ptr(48), []string{"gpt-5.4"}, mustParseRFC3339(t, "2026-12-19T02:00:00+08:00"))
		require.True(t, allowed)
		allowed, _, _ = EvaluateUserAccessWindows(rules, int64Ptr(17), []string{"gpt-6.3-astra"}, mustParseRFC3339(t, "2026-12-19T02:00:00+08:00"))
		require.True(t, allowed)

		// Model-less request is not restricted by model-specific rules.
		allowed, _, _ = EvaluateUserAccessWindows(rules, int64Ptr(48), nil, mustParseRFC3339(t, "2026-12-19T02:00:00+08:00"))
		require.True(t, allowed)
	})

	t.Run("overnight wrap and weekday Sunday->Monday boundary", func(t *testing.T) {
		rules := []UserAccessWindow{
			{
				GroupID:   nil,
				Models:    []string{},
				Weekdays:  []int{7}, // Sunday start
				StartTime: "22:00",
				EndTime:   "06:00",
				Timezone:  "Asia/Shanghai",
				Enabled:   true,
			},
		}
		// 2026-12-20 is Sunday; 2026-12-21 is Monday.
		allowed, _, _ := EvaluateUserAccessWindows(rules, int64Ptr(1), nil, mustParseRFC3339(t, "2026-12-20T21:59:00+08:00"))
		require.False(t, allowed)
		allowed, _, _ = EvaluateUserAccessWindows(rules, int64Ptr(1), nil, mustParseRFC3339(t, "2026-12-20T22:00:00+08:00"))
		require.True(t, allowed)
		allowed, _, _ = EvaluateUserAccessWindows(rules, int64Ptr(1), nil, mustParseRFC3339(t, "2026-12-21T05:59:00+08:00"))
		require.True(t, allowed)
		allowed, _, _ = EvaluateUserAccessWindows(rules, int64Ptr(1), nil, mustParseRFC3339(t, "2026-12-21T06:00:00+08:00"))
		require.False(t, allowed)
		// Sunday early morning belongs to Saturday (6), not allowed.
		allowed, _, _ = EvaluateUserAccessWindows(rules, int64Ptr(1), nil, mustParseRFC3339(t, "2026-12-20T02:00:00+08:00"))
		require.False(t, allowed)
	})

	t.Run("end_time 00:00 runs until end of day", func(t *testing.T) {
		rules := []UserAccessWindow{
			{
				Weekdays:  []int{4}, // Thursday
				StartTime: "09:00",
				EndTime:   "00:00",
				Timezone:  "UTC",
				Enabled:   true,
			},
		}
		allowed, _, _ := EvaluateUserAccessWindows(rules, nil, nil, mustParseRFC3339(t, "2026-12-17T23:59:00Z"))
		require.True(t, allowed)
		allowed, _, _ = EvaluateUserAccessWindows(rules, nil, nil, mustParseRFC3339(t, "2026-12-18T00:00:00Z"))
		require.False(t, allowed)
	})

	t.Run("multiple matching rules combine with OR, disabled ignored, duplicate candidates reject if any blocked", func(t *testing.T) {
		rules := []UserAccessWindow{
			{
				Models:    []string{"gpt-6.3-astra"},
				StartTime: "09:00",
				EndTime:   "12:00",
				Timezone:  "UTC",
				Enabled:   true,
			},
			{
				Models:    []string{"gpt-6.3-astra"},
				StartTime: "14:00",
				EndTime:   "18:00",
				Timezone:  "UTC",
				Enabled:   true,
			},
			{
				Models:    []string{"gpt-5.4"},
				StartTime: "09:00",
				EndTime:   "10:00",
				Timezone:  "UTC",
				Enabled:   false,
			},
		}
		allowed, _, _ := EvaluateUserAccessWindows(rules, nil, []string{"gpt-6.3-astra"}, mustParseRFC3339(t, "2026-12-17T15:00:00Z"))
		require.True(t, allowed)
		allowed, _, _ = EvaluateUserAccessWindows(rules, nil, []string{"gpt-6.3-astra"}, mustParseRFC3339(t, "2026-12-17T13:00:00Z"))
		require.False(t, allowed)
		// Disabled rule for gpt-5.4 is ignored.
		allowed, _, _ = EvaluateUserAccessWindows(rules, nil, []string{"gpt-5.4"}, mustParseRFC3339(t, "2026-12-17T13:00:00Z"))
		require.True(t, allowed)
		// Any blocked candidate in duplicate JSON key set rejects the request.
		allowed, blocked, _ := EvaluateUserAccessWindows(rules, nil, []string{"gpt-5.4", "gpt-6.3-astra"}, mustParseRFC3339(t, "2026-12-17T13:00:00Z"))
		require.False(t, allowed)
		require.Equal(t, "gpt-6.3-astra", blocked)
	})

	t.Run("corrupt timezone fails closed", func(t *testing.T) {
		rules := []UserAccessWindow{
			{
				StartTime: "00:00",
				EndTime:   "23:59",
				Timezone:  "Invalid/Zone",
				Enabled:   true,
			},
		}
		allowed, _, _ := EvaluateUserAccessWindows(rules, nil, []string{"any"}, time.Now())
		require.False(t, allowed)
	})

	t.Run("format summary caps at 3 windows", func(t *testing.T) {
		rules := []UserAccessWindow{
			{Weekdays: []int{1, 2, 3, 4, 5}, StartTime: "09:00", EndTime: "12:00", Timezone: "Asia/Shanghai"},
			{Weekdays: []int{6, 7}, StartTime: "10:00", EndTime: "14:00", Timezone: "Asia/Shanghai"},
			{Weekdays: []int{}, StartTime: "20:00", EndTime: "22:00", Timezone: "UTC"},
			{Weekdays: []int{1, 3}, StartTime: "15:00", EndTime: "16:00", Timezone: "UTC"},
		}
		msg := FormatUserAccessWindowDeniedMessage("gpt-6.3-astra", rules)
		require.Contains(t, msg, `"gpt-6.3-astra"`)
		require.Contains(t, msg, "Mon-Fri 09:00-12:00 Asia/Shanghai")
		require.Contains(t, msg, "Sat-Sun 10:00-14:00 Asia/Shanghai")
		require.Contains(t, msg, "Daily 20:00-22:00 UTC")
		require.Contains(t, msg, "(+1 more)")
	})
}

type stubUserAccessWindowRepo struct {
	listed    []UserAccessWindow
	listErr   error
	replaced  []UserAccessWindow
	replaceTo []UserAccessWindow
	replaceID int64
}

func (s *stubUserAccessWindowRepo) ListByUserID(_ context.Context, _ int64) ([]UserAccessWindow, error) {
	return s.listed, s.listErr
}

func (s *stubUserAccessWindowRepo) ListEnabledByUserID(_ context.Context, _ int64) ([]UserAccessWindow, error) {
	return s.listed, s.listErr
}

func (s *stubUserAccessWindowRepo) ReplaceByUserID(_ context.Context, userID int64, windows []UserAccessWindow) ([]UserAccessWindow, error) {
	s.replaceID = userID
	s.replaced = append([]UserAccessWindow(nil), windows...)
	if s.replaceTo != nil {
		return s.replaceTo, nil
	}
	return windows, nil
}

type accessWindowAPIKeyRepoStub struct {
	APIKeyRepository
	apiKey *APIKey
}

func (s *accessWindowAPIKeyRepoStub) GetByKeyForAuth(_ context.Context, _ string) (*APIKey, error) {
	if s.apiKey == nil {
		return nil, ErrAPIKeyNotFound
	}
	cp := *s.apiKey
	if s.apiKey.User != nil {
		u := *s.apiKey.User
		cp.User = &u
	}
	return &cp, nil
}

func TestAPIKeyService_LoadsAndCachesUserAccessWindowsEvenWithoutGroup(t *testing.T) {
	expected := []UserAccessWindow{{
		ID:        1,
		UserID:    11,
		GroupID:   nil,
		Models:    []string{"gpt-6.3-astra"},
		Weekdays:  []int{1, 2, 3, 4, 5},
		StartTime: "09:00",
		EndTime:   "22:00",
		Timezone:  "Asia/Shanghai",
		Enabled:   true,
	}}
	keyRepo := &accessWindowAPIKeyRepoStub{
		apiKey: &APIKey{
			ID:      50,
			UserID:  11,
			GroupID: nil,
			Status:  StatusActive,
			User:    &User{ID: 11, Status: StatusActive},
		},
	}
	cache := &authCacheStub{}
	cfg := &config.Config{APIKeyAuth: config.APIKeyAuthCacheConfig{L2TTLSeconds: 60, NegativeTTLSeconds: 30}}
	svc := NewAPIKeyService(keyRepo, nil, nil, nil, nil, cache, cfg)
	svc.SetUserAccessWindowRepository(&stubUserAccessWindowRepo{listed: expected})

	got, err := svc.GetByKey(context.Background(), "sk-test-window")
	require.NoError(t, err)
	require.Equal(t, expected, got.AccessWindows())
	require.Len(t, cache.setAuthKeys, 1)

	snap := svc.snapshotFromAPIKey(context.Background(), got)
	require.Equal(t, apiKeyAuthSnapshotVersion, snap.Version)
	roundTrip := svc.snapshotToAPIKey("sk-test-window", snap)
	require.Equal(t, expected, roundTrip.AccessWindows())

	uncached, err := svc.GetByKeyUncached(context.Background(), "sk-test-window")
	require.NoError(t, err)
	require.Equal(t, expected, uncached.AccessWindows())
}

func TestAPIKeyService_FailsClosedWhenAccessWindowLookupFails(t *testing.T) {
	keyRepo := &accessWindowAPIKeyRepoStub{
		apiKey: &APIKey{
			ID:     51,
			UserID: 12,
			Status: StatusActive,
			User:   &User{ID: 12, Status: StatusActive},
		},
	}
	cache := &authCacheStub{}
	cfg := &config.Config{APIKeyAuth: config.APIKeyAuthCacheConfig{L2TTLSeconds: 60, NegativeTTLSeconds: 30}}
	svc := NewAPIKeyService(keyRepo, nil, nil, nil, nil, cache, cfg)
	svc.SetUserAccessWindowRepository(&stubUserAccessWindowRepo{listErr: errors.New("db down")})

	_, err := svc.GetByKey(context.Background(), "sk-test-fail")
	require.Error(t, err)
	require.False(t, errors.Is(err, ErrAPIKeyNotFound))
	require.Empty(t, cache.setAuthKeys)

	_, err = svc.GetByKeyUncached(context.Background(), "sk-test-fail")
	require.Error(t, err)
}

type accessWindowUserRepoStub struct {
	UserRepository
	err error
}

func (s *accessWindowUserRepoStub) GetByID(_ context.Context, id int64) (*User, error) {
	if s.err != nil {
		return nil, s.err
	}
	return &User{ID: id, Status: StatusActive}, nil
}

type accessWindowGroupRepoStub struct {
	GroupRepository
	existing map[int64]bool
}

func (s *accessWindowGroupRepoStub) GetByIDLite(_ context.Context, id int64) (*Group, error) {
	if s.existing[id] {
		return &Group{ID: id}, nil
	}
	return nil, ErrGroupNotFound
}

type awInvalidatorStub struct {
	APIKeyAuthCacheInvalidator
	userIDs []int64
}

func (s *awInvalidatorStub) InvalidateAuthCacheByUserID(_ context.Context, userID int64) {
	s.userIDs = append(s.userIDs, userID)
}

func TestAdminService_UpdateUserAccessWindowsValidatesAndInvalidatesCache(t *testing.T) {
	repo := &stubUserAccessWindowRepo{}
	inv := &awInvalidatorStub{}
	svc := &adminServiceImpl{
		userRepo:             &accessWindowUserRepoStub{},
		groupRepo:            &accessWindowGroupRepoStub{existing: map[int64]bool{48: true}},
		userAccessWindowRepo: repo,
		authCacheInvalidator: inv,
	}

	_, err := svc.UpdateUserAccessWindows(context.Background(), 9, []UserAccessWindowInput{
		{GroupID: int64Ptr(999), StartTime: "09:00", EndTime: "18:00"},
	})
	require.Error(t, err)
	require.Empty(t, repo.replaced)
	require.Empty(t, inv.userIDs)

	saved, err := svc.UpdateUserAccessWindows(context.Background(), 9, []UserAccessWindowInput{
		{GroupID: int64Ptr(48), Models: []string{"gpt-6.3-astra"}, StartTime: "09:00", EndTime: "18:00"},
	})
	require.NoError(t, err)
	require.Len(t, saved, 1)
	require.Equal(t, int64(9), repo.replaceID)
	require.Equal(t, []int64{9}, inv.userIDs)
}
