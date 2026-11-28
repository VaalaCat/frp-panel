package wg

import (
	"errors"
	"fmt"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/samber/lo"
)

// allocateAddressForNetwork IPAM 分配(spec §9.2):desired 为空取网络内最小空闲地址;
// desired 非空则校验在 CIDR 内且未占用,冲突返回明确错误(不静默 fallback)。
// 返回带网络前缀长度的 CIDR 形式(如 10.0.0.5/24)。
// 注意:分配非事务预留,DB 层(network_id, local_address)无唯一索引约束,落库不会拒绝
// 重复地址;CreateWireGuard 创建时会重新读取占用集并再次调用本函数校验(spec §9.2 二次
// 校验),但这只是缩小、不能消除并发窗口。真正的唯一索引加固留待后续评估。
func allocateAddressForNetwork(ctx *app.Context, userInfo models.UserInfo, networkID uint, desired string) (string, error) {
	q := dao.NewQuery(ctx)
	network, err := q.GetNetworkByID(userInfo, networkID)
	if err != nil {
		return "", fmt.Errorf("load network %d: %w", networkID, err)
	}
	used, err := q.GetWireGuardLocalAddressesByNetworkID(userInfo, networkID)
	if err != nil {
		return "", fmt.Errorf("list used addresses: %w", err)
	}
	return allocateAddress(network.CIDR, used, desired)
}

// GetNextAddress 返回网络内下一个可分配地址(IPAM 预取,spec §9.2),供前端向导先展示后提交。
func GetNextAddress(ctx *app.Context, req *pb.GetNextAddressRequest) (*pb.GetNextAddressResponse, error) {
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}
	if req.GetNetworkId() == 0 {
		return nil, errors.New("network_id is required")
	}
	addr, err := allocateAddressForNetwork(ctx, userInfo, uint(req.GetNetworkId()), "")
	if err != nil {
		return nil, err
	}
	return &pb.GetNextAddressResponse{
		Status:  &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"},
		Address: lo.ToPtr(addr),
	}, nil
}
