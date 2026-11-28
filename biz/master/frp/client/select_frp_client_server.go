package client

import (
	"fmt"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	"github.com/samber/lo"
	"gorm.io/datatypes"
)

// selectFRPClientServer saves a snapshot only when the server is explicitly selected.
func selectFRPClientServer(ctx *app.Context, client *models.FRPClient, serverID, connectURL string) error {
	if serverID == "" && connectURL != "" {
		return fmt.Errorf("server connection address requires a selected frp server")
	}
	if serverID == "" {
		client.FRPServerID = nil
		return nil
	}
	if client.ConfigMode != models.FRPConfigModeStructured {
		return fmt.Errorf("convert the frp client to structured config before selecting a server")
	}
	user := common.GetUserInfo(ctx)
	server, err := dao.NewQuery(ctx).GetFRPServer(user, serverID)
	if err != nil {
		return err
	}
	var owner *models.UserEntity
	if server.PlatformAuth {
		owner, err = dao.NewQuery(ctx).GetUserByUserID(user.GetUserID())
		if err != nil {
			return err
		}
	}
	config, err := frpconfig.BindClientServer(client.CommonConfig.Data(), server, owner, client.FRPClientID, connectURL)
	if err != nil {
		return err
	}
	// 更换网关后仍使用当前用户名；平台认证元数据由绑定逻辑按网关类型处理。
	config.User = user.GetUserName()
	client.FRPServerID = lo.ToPtr(serverID)
	client.CommonConfig = datatypes.NewJSONType(config)
	return nil
}
