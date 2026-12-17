//go:build unit

package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type accessWindowsAdminServiceStub struct {
	*stubAdminService
	getWindows []service.UserAccessWindow
	getErr     error
	putInputs  []service.UserAccessWindowInput
	putWindows []service.UserAccessWindow
	putErr     error
}

func (s *accessWindowsAdminServiceStub) GetUserAccessWindows(_ context.Context, _ int64) ([]service.UserAccessWindow, error) {
	return s.getWindows, s.getErr
}

func (s *accessWindowsAdminServiceStub) UpdateUserAccessWindows(_ context.Context, _ int64, inputs []service.UserAccessWindowInput) ([]service.UserAccessWindow, error) {
	s.putInputs = append([]service.UserAccessWindowInput(nil), inputs...)
	return s.putWindows, s.putErr
}

func TestUserHandler_AccessWindows(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("GET returns empty array", func(t *testing.T) {
		svc := &accessWindowsAdminServiceStub{stubAdminService: newStubAdminService()}
		h := &UserHandler{adminService: svc}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/users/7/access-windows", nil)
		c.Params = gin.Params{{Key: "id", Value: "7"}}

		h.GetUserAccessWindows(c)
		require.Equal(t, http.StatusOK, w.Code)
		var resp struct {
			Data struct {
				AccessWindows []service.UserAccessWindow `json:"access_windows"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		require.NotNil(t, resp.Data.AccessWindows)
		require.Empty(t, resp.Data.AccessWindows)
	})

	t.Run("GET rejects invalid user id", func(t *testing.T) {
		h := &UserHandler{adminService: newStubAdminService()}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/users/abc/access-windows", nil)
		c.Params = gin.Params{{Key: "id", Value: "abc"}}
		h.GetUserAccessWindows(c)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("PUT replaces windows and allows empty array", func(t *testing.T) {
		svc := &accessWindowsAdminServiceStub{
			stubAdminService: newStubAdminService(),
			putWindows: []service.UserAccessWindow{{
				ID:        3,
				UserID:    7,
				Models:    []string{"gpt-6.3-astra"},
				Weekdays:  []int{1, 2, 3, 4, 5},
				StartTime: "09:00",
				EndTime:   "22:00",
				Timezone:  "Asia/Shanghai",
				Enabled:   true,
			}},
		}
		h := &UserHandler{adminService: svc}
		body := `{"access_windows":[{"models":["gpt-6.3-astra"],"weekdays":[1,2,3,4,5],"start_time":"09:00","end_time":"22:00","timezone":"Asia/Shanghai","enabled":true}]}`
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPut, "/api/v1/admin/users/7/access-windows", bytes.NewBufferString(body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Params = gin.Params{{Key: "id", Value: "7"}}

		h.UpdateUserAccessWindows(c)
		require.Equal(t, http.StatusOK, w.Code)
		require.Len(t, svc.putInputs, 1)
		require.Contains(t, w.Body.String(), `"gpt-6.3-astra"`)

		// Scoped write-only admin receives only id.
		w2 := httptest.NewRecorder()
		c2, _ := gin.CreateTestContext(w2)
		c2.Request = httptest.NewRequest(http.MethodPut, "/api/v1/admin/users/7/access-windows", bytes.NewBufferString(`{"access_windows":[]}`))
		c2.Request.Header.Set("Content-Type", "application/json")
		c2.Request = c2.Request.WithContext(adminaccess.WithPrincipal(c2.Request.Context(), &adminaccess.Principal{
			Policy: adminaccess.Policy{GlobalPermissions: []string{"users.access_windows.write"}},
		}))
		c2.Params = gin.Params{{Key: "id", Value: "7"}}
		h.UpdateUserAccessWindows(c2)
		require.Equal(t, http.StatusOK, w2.Code)
		require.Empty(t, svc.putInputs)
		require.NotContains(t, w2.Body.String(), `"access_windows"`)
	})

	t.Run("PUT propagates service validation error as 400", func(t *testing.T) {
		svc := &accessWindowsAdminServiceStub{
			stubAdminService: newStubAdminService(),
			putErr:           infraerrors.BadRequest("INVALID_USER_ACCESS_WINDOWS", "bad window"),
		}
		h := &UserHandler{adminService: svc}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPut, "/api/v1/admin/users/7/access-windows", bytes.NewBufferString(`{"access_windows":[]}`))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Params = gin.Params{{Key: "id", Value: "7"}}
		h.UpdateUserAccessWindows(c)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})
}
