package auth

import (
	"context"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/cache"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/samber/lo"
)

func InitAuth(appInstance app.Application) {
	cache.FRPAuthMu.Lock()
	defer cache.FRPAuthMu.Unlock()
	appCtx := app.NewContext(context.Background(), appInstance)
	logger.Logger(appCtx).Info("start to init frp user auth token")

	u, err := dao.NewQuery(appCtx).AdminGetAllUsers()
	if err != nil {
		logger.Logger(context.Background()).WithError(err).Fatalf("init frp user auth token failed")
	}

	lo.ForEach(u, func(user *models.UserEntity, _ int) {
		if user.Valid() && user.GetToken() != "" {
			cache.Get().Set([]byte(user.GetUserName()), []byte(user.GetToken()), 0)
		}
	})

	logger.Logger(appCtx).Infof("init frp user auth token success, count: %d", len(u))
}
