package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	// DefaultUserAccessWindowTimezone 是未指定时区时的默认 IANA 时区。
	DefaultUserAccessWindowTimezone = "Asia/Shanghai"

	maxUserAccessWindowsPerUser = 100
	maxUserAccessWindowTimezone = 64
	maxUserAccessWindowNotesLen = 500
	maxUserAccessWindowSummary  = 3
)

// UserAccessWindow 表示单条用户级周期性时段访问白名单规则。
type UserAccessWindow struct {
	ID        int64     `json:"id,omitempty"`
	UserID    int64     `json:"user_id,omitempty"`
	GroupID   *int64    `json:"group_id"`
	Models    []string  `json:"models"`
	Weekdays  []int     `json:"weekdays"`
	StartTime string    `json:"start_time"`
	EndTime   string    `json:"end_time"`
	Timezone  string    `json:"timezone"`
	Enabled   bool      `json:"enabled"`
	Notes     string    `json:"notes"`
	CreatedAt time.Time `json:"created_at,omitempty"`
	UpdatedAt time.Time `json:"updated_at,omitempty"`
}

// UserAccessWindowInput 是管理端全量替换用户时段规则时的单条输入。
// Enabled 使用指针以便省略时默认启用，避免调用方漏传导致规则静默失效。
type UserAccessWindowInput struct {
	GroupID   *int64   `json:"group_id"`
	Models    []string `json:"models"`
	Weekdays  []int    `json:"weekdays"`
	StartTime string   `json:"start_time"`
	EndTime   string   `json:"end_time"`
	Timezone  string   `json:"timezone"`
	Enabled   *bool    `json:"enabled"`
	Notes     string   `json:"notes"`
}

// UserAccessWindowRepository 负责读写用户的时段访问控制规则。
type UserAccessWindowRepository interface {
	ListByUserID(ctx context.Context, userID int64) ([]UserAccessWindow, error)
	ListEnabledByUserID(ctx context.Context, userID int64) ([]UserAccessWindow, error)
	ReplaceByUserID(ctx context.Context, userID int64, windows []UserAccessWindow) ([]UserAccessWindow, error)
}

var userAccessWindowLocationCache sync.Map // map[string]*time.Location

func loadUserAccessWindowLocation(tz string) (*time.Location, error) {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		return nil, fmt.Errorf("timezone is required")
	}
	if strings.EqualFold(tz, "Local") {
		return nil, fmt.Errorf(`timezone "Local" is not allowed; specify an explicit IANA timezone such as %s`, DefaultUserAccessWindowTimezone)
	}
	if len(tz) > maxUserAccessWindowTimezone {
		return nil, fmt.Errorf("timezone must be at most %d characters", maxUserAccessWindowTimezone)
	}
	if cached, ok := userAccessWindowLocationCache.Load(tz); ok {
		if cachedLoc, valid := cached.(*time.Location); valid && cachedLoc != nil {
			return cachedLoc, nil
		}
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, fmt.Errorf("invalid timezone %q", tz)
	}
	userAccessWindowLocationCache.Store(tz, loc)
	return loc, nil
}

func parseAccessWindowClock(raw string) (string, int, error) {
	s := strings.TrimSpace(raw)
	if len(s) != 5 || s[2] != ':' {
		return "", 0, fmt.Errorf("time must use HH:MM format")
	}
	for _, i := range []int{0, 1, 3, 4} {
		if s[i] < '0' || s[i] > '9' {
			return "", 0, fmt.Errorf("time must use HH:MM format")
		}
	}
	hour := int(s[0]-'0')*10 + int(s[1]-'0')
	minute := int(s[3]-'0')*10 + int(s[4]-'0')
	if hour > 23 || minute > 59 {
		return "", 0, fmt.Errorf("time must be between 00:00 and 23:59")
	}
	return s, hour*60 + minute, nil
}

// NormalizeUserAccessWindows 校验并归一化管理端提交的时段访问规则。
func NormalizeUserAccessWindows(inputs []UserAccessWindowInput) ([]UserAccessWindow, error) {
	if len(inputs) > maxUserAccessWindowsPerUser {
		return nil, infraerrors.BadRequest(
			"INVALID_USER_ACCESS_WINDOWS",
			fmt.Sprintf("at most %d access windows are allowed per user", maxUserAccessWindowsPerUser),
		)
	}
	out := make([]UserAccessWindow, 0, len(inputs))
	for i, in := range inputs {
		ruleNum := i + 1

		var groupID *int64
		if in.GroupID != nil {
			if *in.GroupID <= 0 {
				return nil, infraerrors.BadRequest(
					"INVALID_USER_ACCESS_WINDOWS",
					fmt.Sprintf("rule %d: group_id must be positive", ruleNum),
				)
			}
			gid := *in.GroupID
			groupID = &gid
		}

		models, err := NormalizeUserGroupDeniedModels(in.Models)
		if err != nil {
			msg := err.Error()
			var appErr *infraerrors.ApplicationError
			if errors.As(err, &appErr) && appErr.Message != "" {
				msg = appErr.Message
			}
			return nil, infraerrors.BadRequest(
				"INVALID_USER_ACCESS_WINDOWS",
				fmt.Sprintf("rule %d: %s", ruleNum, msg),
			)
		}
		if models == nil {
			models = []string{}
		}

		weekdays := make([]int, 0, len(in.Weekdays))
		var seenDay [8]bool
		for _, d := range in.Weekdays {
			if d < 1 || d > 7 {
				return nil, infraerrors.BadRequest(
					"INVALID_USER_ACCESS_WINDOWS",
					fmt.Sprintf("rule %d: weekday must be between 1 (Monday) and 7 (Sunday)", ruleNum),
				)
			}
			if seenDay[d] {
				continue
			}
			seenDay[d] = true
			weekdays = append(weekdays, d)
		}
		slices.Sort(weekdays)

		startStr, startMin, err := parseAccessWindowClock(in.StartTime)
		if err != nil {
			return nil, infraerrors.BadRequest(
				"INVALID_USER_ACCESS_WINDOWS",
				fmt.Sprintf("rule %d: invalid start_time: %s", ruleNum, err.Error()),
			)
		}
		endStr, endMin, err := parseAccessWindowClock(in.EndTime)
		if err != nil {
			return nil, infraerrors.BadRequest(
				"INVALID_USER_ACCESS_WINDOWS",
				fmt.Sprintf("rule %d: invalid end_time: %s", ruleNum, err.Error()),
			)
		}
		if startMin == endMin {
			return nil, infraerrors.BadRequest(
				"INVALID_USER_ACCESS_WINDOWS",
				fmt.Sprintf("rule %d: start_time and end_time cannot be the same", ruleNum),
			)
		}

		tz := strings.TrimSpace(in.Timezone)
		if tz == "" {
			tz = DefaultUserAccessWindowTimezone
		}
		if _, err := loadUserAccessWindowLocation(tz); err != nil {
			return nil, infraerrors.BadRequest(
				"INVALID_USER_ACCESS_WINDOWS",
				fmt.Sprintf("rule %d: %s", ruleNum, err.Error()),
			)
		}

		enabled := true
		if in.Enabled != nil {
			enabled = *in.Enabled
		}

		notes := strings.TrimSpace(in.Notes)
		if utf8.RuneCountInString(notes) > maxUserAccessWindowNotesLen {
			return nil, infraerrors.BadRequest(
				"INVALID_USER_ACCESS_WINDOWS",
				fmt.Sprintf("rule %d: notes must be at most %d characters", ruleNum, maxUserAccessWindowNotesLen),
			)
		}

		out = append(out, UserAccessWindow{
			GroupID:   groupID,
			Models:    models,
			Weekdays:  weekdays,
			StartTime: startStr,
			EndTime:   endStr,
			Timezone:  tz,
			Enabled:   enabled,
			Notes:     notes,
		})
	}
	return out, nil
}

func userAccessWindowMatchesGroup(ruleGroupID, reqGroupID *int64) bool {
	if ruleGroupID == nil {
		return true
	}
	return reqGroupID != nil && *ruleGroupID == *reqGroupID
}

func isoWeekday(wd time.Weekday) int {
	if wd == time.Sunday {
		return 7
	}
	return int(wd)
}

func containsWeekday(weekdays []int, day int) bool {
	if len(weekdays) == 0 {
		return true
	}
	return slices.Contains(weekdays, day)
}

// userAccessWindowContains 判断 now 是否落在单条规则的允许窗口内。
// 若规则时区或时间格式异常（如库内脏数据），按 fail-closed 返回 false。
func userAccessWindowContains(w UserAccessWindow, now time.Time) bool {
	loc, err := loadUserAccessWindowLocation(w.Timezone)
	if err != nil {
		return false
	}
	_, startMin, err := parseAccessWindowClock(w.StartTime)
	if err != nil {
		return false
	}
	_, endMin, err := parseAccessWindowClock(w.EndTime)
	if err != nil {
		return false
	}
	if startMin == endMin {
		return false
	}
	local := now.In(loc)
	curMin := local.Hour()*60 + local.Minute()
	day := isoWeekday(local.Weekday())

	if startMin < endMin {
		return curMin >= startMin && curMin < endMin && containsWeekday(w.Weekdays, day)
	}
	// 跨午夜窗口（如 22:00-06:00 或 09:00-00:00）：
	// 午夜前按当天星期判定，午夜后按前一天星期判定。
	if curMin >= startMin {
		return containsWeekday(w.Weekdays, day)
	}
	if curMin < endMin {
		prevDay := day - 1
		if prevDay == 0 {
			prevDay = 7
		}
		return containsWeekday(w.Weekdays, prevDay)
	}
	return false
}

// EvaluateUserAccessWindows 按 (groupID, model) 评估用户启用中的时段访问白名单：
//   - 若请求携带多个候选模型（如重复 JSON 键/大小写变体），逐一校验，任一被拦截即拒绝。
//   - 对每个模型，若至少一条启用规则适用（分组匹配且模型清单为空或匹配该模型），
//     则 now 必须落在至少一条适用规则的窗口内；否则拒绝。
//   - 若请求未携带模型（如无 model 字段的搜索接口），仅评估分组匹配且模型清单为空的规则。
func EvaluateUserAccessWindows(windows []UserAccessWindow, groupID *int64, models []string, now time.Time) (bool, string, []UserAccessWindow) {
	if len(windows) == 0 {
		return true, "", nil
	}

	cleaned := make([]string, 0, len(models))
	for _, m := range models {
		m = strings.TrimSpace(m)
		if m != "" {
			cleaned = append(cleaned, m)
		}
	}

	if len(cleaned) == 0 {
		var applicable []UserAccessWindow
		allowed := false
		for _, w := range windows {
			if !w.Enabled || len(w.Models) > 0 || !userAccessWindowMatchesGroup(w.GroupID, groupID) {
				continue
			}
			applicable = append(applicable, w)
			if !allowed && userAccessWindowContains(w, now) {
				allowed = true
			}
		}
		if len(applicable) == 0 || allowed {
			return true, "", applicable
		}
		return false, "", applicable
	}

	for _, model := range cleaned {
		var applicable []UserAccessWindow
		allowed := false
		for _, w := range windows {
			if !w.Enabled || !userAccessWindowMatchesGroup(w.GroupID, groupID) {
				continue
			}
			if len(w.Models) > 0 && !modelMatchesGroupModelPatterns(w.Models, model) {
				continue
			}
			applicable = append(applicable, w)
			if !allowed && userAccessWindowContains(w, now) {
				allowed = true
			}
		}
		if len(applicable) > 0 && !allowed {
			return false, model, applicable
		}
	}
	return true, "", nil
}

// CheckUserAccessWindows 校验 API Key 所属用户在当前时刻是否允许访问指定候选模型。
// 返回值 blocked 为 true 时，第一返回值为可读拒绝原因。
func CheckUserAccessWindows(apiKey *APIKey, models []string, now time.Time) (string, bool) {
	if apiKey == nil {
		return "", false
	}
	windows := apiKey.AccessWindows()
	if len(windows) == 0 {
		return "", false
	}
	allowed, blockedModel, applicable := EvaluateUserAccessWindows(windows, apiKey.GroupID, models, now)
	if allowed {
		return "", false
	}
	return FormatUserAccessWindowDeniedMessage(blockedModel, applicable), true
}

var accessWindowWeekdayNames = [...]string{"", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

func formatAccessWindowWeekdays(weekdays []int) string {
	if len(weekdays) == 0 || len(weekdays) == 7 {
		return "Daily"
	}
	if slices.Equal(weekdays, []int{1, 2, 3, 4, 5}) {
		return "Mon-Fri"
	}
	if slices.Equal(weekdays, []int{6, 7}) {
		return "Sat-Sun"
	}
	names := make([]string, 0, len(weekdays))
	for _, d := range weekdays {
		if d >= 1 && d <= 7 {
			names = append(names, accessWindowWeekdayNames[d])
		}
	}
	if len(names) == 0 {
		return "Daily"
	}
	return strings.Join(names, ",")
}

// FormatUserAccessWindowDeniedMessage 构造网关返回给客户端的时段拦截说明。
func FormatUserAccessWindowDeniedMessage(blockedModel string, applicable []UserAccessWindow) string {
	limit := min(len(applicable), maxUserAccessWindowSummary)
	parts := make([]string, 0, limit)
	for i := 0; i < limit; i++ {
		w := applicable[i]
		parts = append(parts, fmt.Sprintf("%s %s-%s %s", formatAccessWindowWeekdays(w.Weekdays), w.StartTime, w.EndTime, w.Timezone))
	}
	summary := strings.Join(parts, "; ")
	if extra := len(applicable) - limit; extra > 0 {
		summary += fmt.Sprintf(" (+%d more)", extra)
	}
	if blockedModel != "" {
		if summary == "" {
			return fmt.Sprintf("Model %q is outside allowed access windows", blockedModel)
		}
		return fmt.Sprintf("Model %q is outside allowed access windows (%s)", blockedModel, summary)
	}
	if summary == "" {
		return "Access is outside allowed access windows"
	}
	return fmt.Sprintf("Access is outside allowed access windows (%s)", summary)
}

// AccessWindows 返回 API Key 所属用户启用中的时段访问控制规则（来自认证快照）。
func (k *APIKey) AccessWindows() []UserAccessWindow {
	if k == nil || k.User == nil {
		return nil
	}
	return k.User.UserAccessWindows
}
