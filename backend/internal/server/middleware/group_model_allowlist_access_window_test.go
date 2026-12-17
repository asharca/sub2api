//go:build unit

package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func withFrozenAccessWindowClock(t *testing.T, raw string) {
	t.Helper()
	ts, err := time.Parse(time.RFC3339, raw)
	require.NoError(t, err)
	prev := userAccessWindowNow
	userAccessWindowNow = func() time.Time { return ts }
	t.Cleanup(func() { userAccessWindowNow = prev })
}

func TestGroupModelAllowlist_AccessWindowsEnforcement(t *testing.T) {
	gid := int64(48)
	makeKey := func(windows ...service.UserAccessWindow) *service.APIKey {
		return &service.APIKey{
			ID:      10,
			UserID:  7,
			GroupID: &gid,
			Status:  service.StatusActive,
			User:    &service.User{ID: 7, Status: service.StatusActive, UserAccessWindows: windows},
			Group:   &service.Group{ID: gid, Platform: service.PlatformOpenAI},
		}
	}

	window := service.UserAccessWindow{
		GroupID:   &gid,
		Models:    []string{"gpt-6.3-astra"},
		Weekdays:  []int{1, 2, 3, 4, 5},
		StartTime: "09:00",
		EndTime:   "22:00",
		Timezone:  "Asia/Shanghai",
		Enabled:   true,
	}

	t.Run("outside window returns 403 and marks rejection reasons", func(t *testing.T) {
		withFrozenAccessWindowClock(t, "2026-12-17T23:00:00+08:00")
		gin.SetMode(gin.TestMode)
		router := gin.New()
		var gotIngress IngressRejectReason
		var gotOps string
		router.Use(func(c *gin.Context) {
			c.Set(string(ContextKeyAPIKey), makeKey(window))
			c.Next()
			gotIngress, _ = GetIngressRejectReason(c)
			gotOps = service.OpsClientBusinessLimitedReason(c)
		})
		router.Use(GroupModelAllowlist())
		router.POST("/v1/responses", func(c *gin.Context) { c.Status(http.StatusOK) })
		router.GET("/v1/models", func(c *gin.Context) { c.Status(http.StatusOK) })
		router.GET("/v1/models/:model", func(c *gin.Context) { c.Status(http.StatusOK) })

		w := doJSON(t, router, http.MethodPost, "/v1/responses", `{"model":"gpt-6.3-astra"}`)
		require.Equal(t, http.StatusForbidden, w.Code)
		require.Contains(t, w.Body.String(), "outside allowed access windows")
		require.Equal(t, IngressRejectAccessWindow, gotIngress)
		require.Equal(t, service.OpsClientBusinessLimitedReasonLocalPolicyDenied, gotOps)

		// Read-only metadata GET endpoints remain accessible.
		req := httptest.NewRequest(http.MethodGet, "/v1/models/gpt-6.3-astra", nil)
		wGet := httptest.NewRecorder()
		router.ServeHTTP(wGet, req)
		require.Equal(t, http.StatusOK, wGet.Code)
	})

	t.Run("inside window passes and respects Anthropic/Google paths when blocked", func(t *testing.T) {
		withFrozenAccessWindowClock(t, "2026-12-17T10:30:00+08:00")
		router, calls := newGroupModelAllowlistTestRouter(makeKey(window), "/v1")
		w := doJSON(t, router, http.MethodPost, "/v1/chat/completions", `{"model":"gpt-6.3-astra"}`)
		require.Equal(t, http.StatusOK, w.Code)
		require.Len(t, *calls, 1)

		withFrozenAccessWindowClock(t, "2026-12-17T02:00:00+08:00")
		groupWide := service.UserAccessWindow{
			GroupID:   &gid,
			Models:    []string{},
			StartTime: "09:00",
			EndTime:   "22:00",
			Timezone:  "Asia/Shanghai",
			Enabled:   true,
		}
		anthropicRouter, _ := newGroupModelAllowlistTestRouter(makeKey(groupWide), "/v1")
		wAnth := doJSON(t, anthropicRouter, http.MethodPost, "/v1/messages", `{"model":"claude-sonnet"}`)
		require.Equal(t, http.StatusForbidden, wAnth.Code)
		require.True(t, strings.Contains(wAnth.Body.String(), "outside allowed access windows"))

		geminiRouter, _ := newGroupModelAllowlistTestRouter(makeKey(groupWide), "/v1beta")
		wGem := doJSON(t, geminiRouter, http.MethodPost, "/v1beta/models/gemini-2.5-pro:generateContent", `{}`)
		require.Equal(t, http.StatusForbidden, wGem.Code)

		// Realtime GET upgrade is still enforced.
		reqRT := httptest.NewRequest(http.MethodGet, "/v1/realtime?model=grok-voice", nil)
		wRT := httptest.NewRecorder()
		anthropicRouter.ServeHTTP(wRT, reqRT)
		require.Equal(t, http.StatusForbidden, wRT.Code)
	})

	t.Run("group-wide rule blocks model-less POST and Responses WS handshake", func(t *testing.T) {
		withFrozenAccessWindowClock(t, "2026-12-17T02:00:00+08:00")
		groupWide := service.UserAccessWindow{
			GroupID:   &gid,
			StartTime: "09:00",
			EndTime:   "22:00",
			Timezone:  "Asia/Shanghai",
			Enabled:   true,
		}
		gin.SetMode(gin.TestMode)
		router := gin.New()
		router.Use(func(c *gin.Context) {
			c.Set(string(ContextKeyAPIKey), makeKey(groupWide))
			c.Next()
		})
		router.Use(GroupModelAllowlist())
		router.POST("/v1/alpha/search", func(c *gin.Context) { c.Status(http.StatusOK) })
		router.GET("/v1/responses", func(c *gin.Context) { c.Status(http.StatusOK) })
		router.GET("/v1/models", func(c *gin.Context) { c.Status(http.StatusOK) })
		router.DELETE("/v1/images/batches/:id", func(c *gin.Context) { c.Status(http.StatusOK) })

		wSearch := doJSON(t, router, http.MethodPost, "/v1/alpha/search", `{"query":"hi"}`)
		require.Equal(t, http.StatusForbidden, wSearch.Code)

		wWS := httptest.NewRecorder()
		router.ServeHTTP(wWS, httptest.NewRequest(http.MethodGet, "/v1/responses", nil))
		require.Equal(t, http.StatusForbidden, wWS.Code)

		wModels := httptest.NewRecorder()
		router.ServeHTTP(wModels, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
		require.Equal(t, http.StatusOK, wModels.Code)

		wDel := httptest.NewRecorder()
		router.ServeHTTP(wDel, httptest.NewRequest(http.MethodDelete, "/v1/images/batches/1", nil))
		require.Equal(t, http.StatusOK, wDel.Code)
	})
}

func TestNewAPIKeyAuthRevalidator_RejectsOutsideAccessWindow(t *testing.T) {
	withFrozenAccessWindowClock(t, "2026-12-17T23:30:00+08:00")
	key := queueAuthTestKey(service.StatusActive, 2)
	key.User.UserAccessWindows = []service.UserAccessWindow{{
		GroupID:   key.GroupID,
		Models:    []string{"gpt-6.3-astra"},
		StartTime: "09:00",
		EndTime:   "22:00",
		Timezone:  "Asia/Shanghai",
		Enabled:   true,
	}}
	revalidate := newAPIKeyAuthRevalidator(func(context.Context, string) (*service.APIKey, error) {
		return key, nil
	}, key.Key, "", key)

	ctx := service.WithAPIKeyQueueRequestPermissions(context.Background(), service.APIKeyQueueRequestPermissions{
		Models: []string{"gpt-6.3-astra"},
	})
	_, err := revalidate(ctx)
	require.Error(t, err)
	var appErr *infraerrors.ApplicationError
	require.ErrorAs(t, err, &appErr)
	require.Equal(t, int32(http.StatusForbidden), appErr.Code)
	require.Equal(t, "ACCESS_WINDOW_RESTRICTED", appErr.Reason)

	// Unrestricted model passes.
	ctxOther := service.WithAPIKeyQueueRequestPermissions(context.Background(), service.APIKeyQueueRequestPermissions{
		Models: []string{"gpt-5.4"},
	})
	limit, err := revalidate(ctxOther)
	require.NoError(t, err)
	require.Equal(t, 2, limit)
}
