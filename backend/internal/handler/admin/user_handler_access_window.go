package admin

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// UpdateUserAccessWindowsRequest 是 PUT /admin/users/:id/access-windows 的请求体。
// 使用全量替换语义；传入空数组表示清空该用户的全部时段访问控制规则。
type UpdateUserAccessWindowsRequest struct {
	AccessWindows []service.UserAccessWindowInput `json:"access_windows" binding:"required"`
}

// GetUserAccessWindows GET /admin/users/:id/access-windows
func (h *UserHandler) GetUserAccessWindows(c *gin.Context) {
	userID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || userID <= 0 {
		response.BadRequest(c, "Invalid user ID")
		return
	}
	windows, err := h.adminService.GetUserAccessWindows(c.Request.Context(), userID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if windows == nil {
		windows = []service.UserAccessWindow{}
	}
	response.Success(c, gin.H{"access_windows": windows})
}

// UpdateUserAccessWindows PUT /admin/users/:id/access-windows
func (h *UserHandler) UpdateUserAccessWindows(c *gin.Context) {
	userID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || userID <= 0 {
		response.BadRequest(c, "Invalid user ID")
		return
	}
	var req UpdateUserAccessWindowsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	windows, err := h.adminService.UpdateUserAccessWindows(c.Request.Context(), userID, req.AccessWindows)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if scopedAdminWriteOnly(c, "users.access_windows.read") {
		response.Success(c, gin.H{"id": userID})
		return
	}
	if windows == nil {
		windows = []service.UserAccessWindow{}
	}
	response.Success(c, gin.H{"access_windows": windows})
}
