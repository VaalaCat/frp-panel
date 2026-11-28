package wg

import (
	"errors"
	"fmt"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	wgsvc "github.com/VaalaCat/frp-panel/services/wg"
	"github.com/samber/lo"
)

// RotateWireGuardKey 轮换成员密钥对(spec §7)。
// managed:新私钥落库 → NotifyNetworkChanged 推送 → 本节点因 NeedRecreate 重建接口,
// 全网 peer 秒级拿到新公钥(一期推送机制)。
// external 面板生成模式:换钥后旧 conf 失效,响应直接携带新 conf(UI 强提示重新导入)。
// external 用户公钥模式:面板不持有私钥,无从轮换——只能删除重建或用户提交新公钥。
func RotateWireGuardKey(ctx *app.Context, req *pb.RotateWireGuardKeyRequest) (*pb.RotateWireGuardKeyResponse, error) {
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}
	q := dao.NewQuery(ctx)
	dev, err := q.GetWireGuardByID(userInfo, uint(req.GetWireguardId()))
	if err != nil {
		return nil, err
	}
	if dev.MemberKind == defs.WGMemberExternal && dev.PrivateKey == "" {
		return nil, errors.New("cannot rotate a user-supplied public key; delete and re-create the device or submit a new public key")
	}

	keys := wgsvc.GenerateKeys()
	dev.PrivateKey = keys.PrivateKeyBase64
	dev.PublicKey = "" // 面板生成模式下公钥恒由私钥派生
	if err := dao.NewMutation(ctx).UpdateWireGuard(userInfo, dev.ID, dev); err != nil {
		return nil, fmt.Errorf("persist rotated key: %w", err)
	}
	DefaultNotifier.Notify(ctx, dev.NetworkID)

	resp := &pb.RotateWireGuardKeyResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"},
	}
	if dev.MemberKind == defs.WGMemberExternal {
		conf, _, err := GenExternalDeviceConf(ctx, userInfo, dev.ID)
		if err != nil {
			return nil, fmt.Errorf("key rotated but conf regeneration failed: %w", err)
		}
		resp.Conf = lo.ToPtr(conf)
	}
	return resp, nil
}
