package middleware

import (
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
)

// AuthCtx 查询并校验当前账户，保存到请求上下文。
func AuthCtx(appInstance app.Application) func(*gin.Context) {
	return func(c *gin.Context) {
		var uid int64
		var err error
		var u *models.UserEntity
		appCtx := app.NewContext(c, appInstance)

		defer func() {
			logger.Logger(c).Debugf("finish auth user middleware")
		}()

		// 1. 按凭据中的用户 ID 读取账户。
		userID, err := cast.ToIntE(c.Value(defs.UserIDKey))
		if err != nil {
			logger.Logger(c).WithError(err).Errorf("invalid user id: %v", c.Value(defs.UserIDKey))
			common.ErrUnAuthorized(c, "token invalid")
			c.Abort()
			return
		}

		u, err = dao.NewQuery(appCtx).GetUserByUserID(userID)
		if err != nil {
			logger.Logger(c).WithError(err).Errorf("get user by user id failed, userID: [%d]", userID)
			common.ErrUnAuthorized(c, "token invalid")
			c.Abort()
			return
		}

		// 2. API Token 的租户必须与账户当前租户一致。
		if tenantID, ok := c.Get(apiTokenTenantIDKey); ok && tenantID != u.GetTenantID() {
			common.ErrUnAuthorized(c, "token invalid")
			c.Abort()
			return
		}

		// 3. 将有效账户交给后续中间件。
		logger.Logger(c).Debugf("auth middleware authed user is: [%+v]", u)

		if u.Valid() {
			logger.Logger(c).Debugf("set auth user to context, login success")
			c.Set(defs.UserInfoKey, u)
			c.Next()
			return
		} else {
			if uid == 1 {
				logger.Logger(c).Debugf("seems to be admin assign token login")
				c.Next()
				return
			}
			logger.Logger(c).Errorf("invalid authorization, auth ctx middleware login failed")
			common.ErrUnAuthorized(c, "token invalid")
			c.Abort()
			return
		}
	}
}

// AuthAdmin 校验当前账户的管理员角色。
func AuthAdmin(c *gin.Context) {
	// 1. 仅允许管理员继续处理请求。
	u := common.GetUserInfo(c)
	if u == nil || !u.IsAdmin() {
		common.ErrUnAuthorized(c, "permission denied")
		c.Abort()
		return
	}
	c.Next()
}
