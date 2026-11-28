package wg

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	wgsvc "github.com/VaalaCat/frp-panel/services/wg"
	"github.com/samber/lo"
)

// PlaceholderExternalPrivateKey 用户提交公钥模式(spec §5.4)下面板不持有私钥,导出的
// wg-quick conf 里 PrivateKey 留占位符,提示用户自行替换(spec §5.3)。
const PlaceholderExternalPrivateKey = "REPLACE_WITH_YOUR_PRIVATE_KEY"

// networkMembersUpdatedSince 判断 networkMembers(网络内全部成员,含 dev 自身)里是否有任意
// 一行在 since 之后有更新。不排除 dev 自身:GenExternalDeviceConf 落库时,ConfGeneratedAt
// 恒等于同一次 UpdateWireGuardConfGeneratedAt 写入的、来自本次 Save 的 dev 自己的 UpdatedAt
// (而不是独立的 time.Now() 捕获,见 GenExternalDeviceConf 尾部注释),因此 dev 自己永远不会
// After(自己的 ConfGeneratedAt)——"相等"不满足 After 语义,天然不需要也不能排除自身:排除
// 会导致设备自身的合法变更(如 spec §11 更换接入点)永远无法让 conf 被判定为过期。
func networkMembersUpdatedSince(networkMembers []*models.WireGuard, since time.Time) bool {
	for _, m := range networkMembers {
		if m.UpdatedAt.After(since) {
			return true
		}
	}
	return false
}

// externalConfStale 供 List/Get 只读路径填充 conf_stale(spec §5.3):从未导出过
// (ConfGeneratedAt==nil,提示用户需要生成)或网络内任意成员(含自身,见
// networkMembersUpdatedSince)在上次导出之后有更新(粗粒度但安全:误报只是提醒用户重导一次)。
func externalConfStale(dev *models.WireGuard, networkMembers []*models.WireGuard) bool {
	if dev.ConfGeneratedAt == nil {
		return true
	}
	return networkMembersUpdatedSince(networkMembers, *dev.ConfGeneratedAt)
}

// GenExternalDeviceConf 生成标准 wg-quick 配置(spec §5.3):[Interface] 用设备自己的地址与
// 私钥(或用户提交公钥模式下的占位符),[Peer] 指向接入点的公钥与 UDP advertised endpoint,
// AllowedIPs 为网络 CIDR 并入全网其它成员的宣告子网。返回的 stale 表示"本次导出前,库里记录
// 的上一次导出是否已过期"；成功后刷新 ConfGeneratedAt(Task 15 密钥轮换复用本函数)。
func GenExternalDeviceConf(ctx *app.Context, userInfo models.UserInfo, wgID uint) (string, bool, error) {
	q := dao.NewQuery(ctx)
	dev, err := q.GetWireGuardByID(userInfo, wgID)
	if err != nil {
		return "", false, err
	}
	if dev.MemberKind != defs.WGMemberExternal {
		return "", false, errors.New("not an external device")
	}

	ap, err := q.GetWireGuardByID(userInfo, dev.AccessPointWGIDOrZero())
	if err != nil {
		return "", false, fmt.Errorf("load access point: %w", err)
	}
	apPub, err := ap.DerivePublicKey()
	if err != nil {
		return "", false, err
	}
	var apEndpoint string
	for _, ep := range ap.AdvertisedEndpoints {
		if wgsvc.EndpointTransportName(ep) == defs.TransportUDP {
			apEndpoint = fmt.Sprintf("%s:%d", ep.Host, ep.Port)
			break
		}
	}
	if apEndpoint == "" {
		return "", false, fmt.Errorf("access point %d has no udp advertised endpoint; configure one before exporting the device conf", ap.ID)
	}

	network, err := q.GetNetworkByID(userInfo, dev.NetworkID)
	if err != nil {
		return "", false, err
	}
	members, err := q.GetWireGuardsByNetworkID(userInfo, dev.NetworkID)
	if err != nil {
		return "", false, err
	}

	// GenExternalDeviceConf 自己的 stale 返回值语义与 List/Get 的 conf_stale 不同:首次导出
	// (ConfGeneratedAt==nil)没有"上一份 conf"可比较,应为 false(刚生成的这份显然不是过期的);
	// 只有存在上一份导出记录时,才判断网络成员是否在其后有更新。
	stale := false
	if dev.ConfGeneratedAt != nil {
		stale = networkMembersUpdatedSince(members, *dev.ConfGeneratedAt)
	}

	allowed := []string{network.CIDR}
	for _, m := range members {
		if m.ID == dev.ID {
			continue
		}
		allowed = append(allowed, m.AdvertisedRoutes...) // 全网宣告子网并入(spec §5.3)
	}

	privLine := dev.PrivateKey
	if privLine == "" {
		privLine = PlaceholderExternalPrivateKey // 用户提交公钥模式(spec §5.4)
	}
	var b strings.Builder
	b.WriteString("[Interface]\n")
	fmt.Fprintf(&b, "PrivateKey = %s\n", privLine)
	fmt.Fprintf(&b, "Address = %s\n", dev.LocalAddress)
	if len(dev.DnsServers) > 0 {
		fmt.Fprintf(&b, "DNS = %s\n", strings.Join(dev.DnsServers, ", "))
	}
	b.WriteString("\n[Peer]\n")
	fmt.Fprintf(&b, "PublicKey = %s\n", apPub)
	fmt.Fprintf(&b, "Endpoint = %s\n", apEndpoint)
	fmt.Fprintf(&b, "AllowedIPs = %s\n", strings.Join(allowed, ", "))
	fmt.Fprintf(&b, "PersistentKeepalive = %d\n", defs.DefaultPersistentKeepalive)

	// 不用独立 time.Now() 赋 ConfGeneratedAt(旧实现的问题根源:与 dev 自己的 UpdatedAt 存在
	// 微秒级不确定的先后差,只能靠"排除自身"硬堵,代价是设备自身的合法变更——如 spec §11
	// 更换接入点——永远无法让 conf 被判定为过期)。改为让 Save 先跑,读回 gorm 这次 auto
	// -update-time 回调原地写入 dev.UpdatedAt 的确切值(见 dao.UpdateWireGuardConfGeneratedAt
	// 注释),原样复制为 ConfGeneratedAt——恒等而不是"晚于",After() 对相等值恒 false。
	m := dao.NewMutation(ctx)
	if err := m.UpdateWireGuard(userInfo, dev.ID, dev); err != nil {
		return "", false, fmt.Errorf("record conf export time: %w", err)
	}
	genAt := dev.UpdatedAt
	dev.ConfGeneratedAt = &genAt
	if err := m.UpdateWireGuardConfGeneratedAt(userInfo, dev.ID, genAt); err != nil {
		return "", false, fmt.Errorf("record conf export time: %w", err)
	}
	return b.String(), stale, nil
}

// GetExternalDeviceConf 是 POST /wg/external_device_conf 的 handler:导出指定 external
// 设备的 wg-quick conf。
func GetExternalDeviceConf(ctx *app.Context, req *pb.GetExternalDeviceConfRequest) (*pb.GetExternalDeviceConfResponse, error) {
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}
	conf, stale, err := GenExternalDeviceConf(ctx, userInfo, uint(req.GetWireguardId()))
	if err != nil {
		return nil, err
	}
	return &pb.GetExternalDeviceConfResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"},
		Conf:   lo.ToPtr(conf),
		Stale:  lo.ToPtr(stale),
	}, nil
}
