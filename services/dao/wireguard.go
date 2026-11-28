package dao

import (
	"fmt"
	"strings"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"gorm.io/gorm"
)

var ErrWireGuardPortInUse error = &app.RespError{Code: pb.RespCode_RESP_CODE_CONFLICT, Message: "listen port is already used on this node"}

type WireGuardQuery interface {
	GetWireGuardResourceIDByUUID(userInfo models.UserInfo, resourceTable, resourceUUID string) (uint32, error)
	GetWireGuardByID(userInfo models.UserInfo, id uint) (wireGuard *models.WireGuard, err error)
	AdminGetWireGuardByAgentIDAndInterfaceName(agentID, interfaceName string) (wireGuard *models.WireGuard, err error)
	GetWireGuardsByNetworkID(userInfo models.UserInfo, networkID uint) (wireGuards []*models.WireGuard, err error)
	GetWireGuardDisplayNamesByIDs(userInfo models.UserInfo, networkID uint, ids []uint) (names map[uint32]string, err error)
	GetWireGuardLocalAddressesByNetworkID(userInfo models.UserInfo, networkID uint) (addresses []string, err error)
	ListWireGuardsWithFilters(userInfo models.UserInfo, page, pageSize int, filter *models.WireGuardEntity, keyword string) (wireGuards []*models.WireGuard, err error)
	AdminListWireGuardsWithAgentID(agentID string) (wireGuards []*models.WireGuard, err error)
	AdminListWireGuardsWithNetworkIDs(networkIDs []uint) (wireGuards []*models.WireGuard, err error)
	CountWireGuardsWithFilters(userInfo models.UserInfo, filter *models.WireGuardEntity, keyword string) (count int64, err error)
	// CountWireGuardsByAccessPointWGID 统计以 apID 为接入点的成员数(D-ap 拒删守卫用)。
	CountWireGuardsByAccessPointWGID(userInfo models.UserInfo, apID uint) (count int64, err error)
}

type WireGuardMutation interface {
	CreateWireGuard(userInfo models.UserInfo, wg *models.WireGuard) (err error)
	UpdateWireGuard(userInfo models.UserInfo, id uint, wg *models.WireGuard) (err error)
	// UpdateWireGuardConfGeneratedAt 单列刷新 external 设备的 ConfGeneratedAt,不触碰
	// UpdatedAt(UpdateColumn 跳过 gorm 的 auto-update-time 回调,详见实现注释)。
	UpdateWireGuardConfGeneratedAt(userInfo models.UserInfo, id uint, at time.Time) (err error)
	DeleteWireGuard(userInfo models.UserInfo, id uint) (err error)
}

type wireGuardQuery struct{ *queryImpl }
type wireGuardMutation struct{ *mutationImpl }

func newWireGuardQuery(base *queryImpl) WireGuardQuery          { return &wireGuardQuery{base} }
func newWireGuardMutation(base *mutationImpl) WireGuardMutation { return &wireGuardMutation{base} }

func (m *wireGuardMutation) CreateWireGuard(userInfo models.UserInfo, wg *models.WireGuard) error {
	if err := validateWireGuardForCreate(wg); err != nil {
		return err
	}

	wg.UserId = uint32(userInfo.GetUserID())
	wg.TenantId = uint32(userInfo.GetTenantID())

	db := m.ctx.GetApp().GetDBManager().GetDefaultDB()
	if err := PrepareWireGuardPorts(db, wg); err != nil {
		return err
	}
	// Endpoint 的 Agent 归属校验及创建、复用、解绑由业务层维护。
	// 此处只保存 WireGuard，避免 GORM 自动写入未经业务层处理的关联端点。
	return db.Omit("AdvertisedEndpoints").Create(wg).Error
}

// PrepareWireGuardPorts 写库前调用：WsListenPort 为 0 时改成 ListenPort；同一 agent 上的其他接口
// （排除 wg.ID）占用了相同的 UDP 端口，或相同的实际 WS 端口（ws_listen_port 为 0 时取
// listen_port，agent 启动 WS 服务时就是这么取的）时，返回 ErrWireGuardPortInUse。
// AgentID 为 nil（external 成员）时不处理；值为 0 的一侧不检查。查询用 Unscoped，与唯一索引的范围一致。
func PrepareWireGuardPorts(tx *gorm.DB, wg *models.WireGuard) error {
	if wg == nil || wg.WireGuardEntity == nil || wg.AgentID == nil {
		return nil
	}
	if wg.WsListenPort == 0 {
		wg.WsListenPort = wg.ListenPort
	}

	var conditions []string
	var args []any
	if wg.ListenPort != 0 {
		conditions = append(conditions, "listen_port = ?")
		args = append(args, wg.ListenPort)
	}
	if wg.WsListenPort != 0 {
		conditions = append(conditions, "ws_listen_port = ?", "(ws_listen_port = 0 AND listen_port = ?)")
		args = append(args, wg.WsListenPort, wg.WsListenPort)
	}
	if len(conditions) == 0 {
		return nil
	}

	var occupied int64
	err := tx.Unscoped().Model(&models.WireGuard{}).
		Where("agent_id = ? AND id <> ?", *wg.AgentID, wg.ID).
		Where("("+strings.Join(conditions, " OR ")+")", args...).
		Count(&occupied).Error
	if err != nil {
		return fmt.Errorf("check wireguard ports on agent %s: %w", *wg.AgentID, err)
	}
	if occupied > 0 {
		return ErrWireGuardPortInUse
	}
	return nil
}

func validateWireGuardForCreate(wg *models.WireGuard) error {
	if wg == nil || wg.WireGuardEntity == nil {
		return fmt.Errorf("invalid wireguard entity")
	}
	if wg.DisplayName == "" || wg.LocalAddress == "" || (wg.PrivateKey == "" && wg.PublicKey == "") {
		return fmt.Errorf("invalid wireguard fields")
	}
	if wg.MemberKind != defs.WGMemberExternal && wg.Name == "" {
		return fmt.Errorf("invalid wireguard fields")
	}
	return nil
}

func (m *wireGuardMutation) UpdateWireGuard(userInfo models.UserInfo, id uint, wg *models.WireGuard) error {
	if id == 0 || wg == nil || wg.WireGuardEntity == nil {
		return fmt.Errorf("invalid wireguard id or entity")
	}

	wg.UserId = uint32(userInfo.GetUserID())
	wg.TenantId = uint32(userInfo.GetTenantID())

	db := m.ctx.GetApp().GetDBManager().GetDefaultDB()

	wg.Model = gorm.Model{ID: id}
	if err := PrepareWireGuardPorts(db, wg); err != nil {
		return err
	}
	// D-ct:Save 是整行覆盖式更新,上面这行重置过的 wg.Model.CreatedAt 是零值,不 Omit 会把
	// created_at 列写成零值时间,抹掉真实创建时间(已实测 db.Omit("CreatedAt") 足以避免,
	// 不需要多查一次现有行)。同 CreateWireGuard:一并 Omit "AdvertisedEndpoints",阻止 GORM
	// 把恒非 nil、但每个元素缺 AgentID 的关联切片当 upsert 自动落库(见 CreateWireGuard 内的
	// 详细注释)——wireguard_update.go 的"端点赋值与解绑"三步已经是该关联的唯一权威写入口。
	//
	// behavior change: 之前这里在 wg.AdvertisedEndpoints != nil 时(FromPB 恒 make 出非 nil
	// 切片,等于恒成立)先 Association("AdvertisedEndpoints").Unscoped().Clear() 硬删该成员名下
	// 全部 endpoint,指望自动关联 upsert 把它们"复活"——但上面加了 Omit("AdvertisedEndpoints")
	// 后自动 upsert 再也不会跑,Clear 就成了纯粹的单向硬删:wireguard_update.go 的三步端点赋值
	// /解绑读到的 currentList 已经被这里删空,回填时对已回收 ID 调 GetEndpointByID 直接
	// "record not found";rotate_key.go/external_device_conf.go/external_device.go 调用
	// UpdateWireGuard 时根本不做端点回填,端点因此被静默永久清空(FINDING Critical-2/3)。
	// 已核对全部四个调用方(wireguard_update.go 自己有三步端点回填、其余三处均不需要 dao 层
	// 代劳清端点),没有任何调用方依赖这个 Clear,直接删掉。
	return db.Omit("CreatedAt", "AdvertisedEndpoints", "uuid").Where(&models.WireGuard{Model: gorm.Model{ID: id}, WireGuardEntity: &models.WireGuardEntity{
		UserId:   uint32(userInfo.GetUserID()),
		TenantId: uint32(userInfo.GetTenantID()),
	}}).Save(wg).Error
}

// UpdateWireGuardConfGeneratedAt 单独写 conf_generated_at 一列。调用方(GenExternalDeviceConf)
// 必须传入同一次 UpdateWireGuard(Save)调用后,gorm 的 auto-update-time 回调实际写入该行的
// UpdatedAt 值(而不是另起一次 time.Now()),从而保证 ConfGeneratedAt == 该次导出自身的
// UpdatedAt 恒成立——相等不满足 time.Time.After 语义,staleness 判断因此不再需要排除自身。
// 用 UpdateColumn(而非 Update/Updates)是关键:它设置 SkipHooks=true,
// gorm 结构体更新路径里"AutoUpdateTime 字段无条件用 stmt.DB.NowFunc() 覆盖"的逻辑
// (callbacks/update.go:ConvertToAssignments)因此不会跑,updated_at 列不会被这次调用二次覆盖。
func (m *wireGuardMutation) UpdateWireGuardConfGeneratedAt(userInfo models.UserInfo, id uint, at time.Time) error {
	if id == 0 {
		return fmt.Errorf("invalid wireguard id")
	}
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB()
	return db.Model(&models.WireGuard{}).
		Where(&models.WireGuard{Model: gorm.Model{ID: id}, WireGuardEntity: &models.WireGuardEntity{
			UserId:   uint32(userInfo.GetUserID()),
			TenantId: uint32(userInfo.GetTenantID()),
		}}).
		UpdateColumn("conf_generated_at", at).Error
}

func (m *wireGuardMutation) DeleteWireGuard(userInfo models.UserInfo, id uint) error {
	if id == 0 {
		return fmt.Errorf("invalid wireguard id")
	}
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB()
	return db.Unscoped().Where(&models.WireGuard{
		Model: gorm.Model{ID: id},
		WireGuardEntity: &models.WireGuardEntity{
			UserId:   uint32(userInfo.GetUserID()),
			TenantId: uint32(userInfo.GetTenantID()),
		},
	}).Delete(&models.WireGuard{}).Error
}

func (q *wireGuardQuery) GetWireGuardByID(userInfo models.UserInfo, id uint) (*models.WireGuard, error) {
	if id == 0 {
		return nil, fmt.Errorf("invalid wireguard id")
	}
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()
	var m models.WireGuard
	if err := db.
		Preload("AdvertisedEndpoints", ownedEndpointAssociation(userInfo)).
		Preload("Network", ownedWireGuardAssociation(userInfo)).
		Preload("AccessPoint", ownedWireGuardAssociation(userInfo)).
		Where(&models.WireGuard{
			Model: gorm.Model{ID: id},
			WireGuardEntity: &models.WireGuardEntity{
				UserId:   uint32(userInfo.GetUserID()),
				TenantId: uint32(userInfo.GetTenantID()),
			},
		}).First(&m).Error; err != nil {
		return nil, err
	}
	return &m, nil
}

func (q *wireGuardQuery) AdminGetWireGuardByAgentIDAndInterfaceName(agentID, interfaceName string) (*models.WireGuard, error) {
	if agentID == "" || interfaceName == "" {
		return nil, fmt.Errorf("invalid client id or interface name")
	}
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()
	var m models.WireGuard

	if err := db.Where(&models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		AgentID: &agentID,
		Name:    interfaceName,
	}}).First(&m).Error; err != nil {
		return nil, err
	}
	return &m, nil
}

func (q *wireGuardQuery) GetWireGuardsByNetworkID(userInfo models.UserInfo, networkID uint) ([]*models.WireGuard, error) {
	if networkID == 0 {
		return nil, fmt.Errorf("invalid network id")
	}
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()
	var list []*models.WireGuard
	if err := db.Preload("Network", ownedWireGuardAssociation(userInfo)).
		Preload("AccessPoint", ownedWireGuardAssociation(userInfo)).
		Preload("AdvertisedEndpoints", ownedEndpointAssociation(userInfo)).
		Where(&models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
			UserId:    uint32(userInfo.GetUserID()),
			TenantId:  uint32(userInfo.GetTenantID()),
			NetworkID: networkID,
		}}).
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (q *wireGuardQuery) GetWireGuardDisplayNamesByIDs(userInfo models.UserInfo, networkID uint, ids []uint) (map[uint32]string, error) {
	names := make(map[uint32]string, len(ids))
	if len(ids) == 0 {
		return names, nil
	}
	if networkID == 0 {
		return nil, fmt.Errorf("invalid network id")
	}
	type wireGuardDisplayName struct {
		ID          uint
		DisplayName string
	}
	var rows []wireGuardDisplayName
	// behavior change: route history labels read only requested current rows in the verified owner/network scope.
	if err := q.ctx.GetApp().GetDBManager().GetDefaultDB().Model(&models.WireGuard{}).
		Select("id", "display_name").
		Where(&models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
			UserId: uint32(userInfo.GetUserID()), TenantId: uint32(userInfo.GetTenantID()), NetworkID: networkID,
		}}).
		Where("id IN ?", ids).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		names[uint32(row.ID)] = row.DisplayName
	}
	return names, nil
}

func (q *wireGuardQuery) GetWireGuardLocalAddressesByNetworkID(userInfo models.UserInfo, networkID uint) ([]string, error) {
	if networkID == 0 {
		return nil, fmt.Errorf("invalid network id")
	}
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()
	var list []string
	if err := db.Model(&models.WireGuard{}).Where(&models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		UserId:    uint32(userInfo.GetUserID()),
		TenantId:  uint32(userInfo.GetTenantID()),
		NetworkID: networkID,
	}}).Pluck("local_address", &list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (q *wireGuardQuery) ListWireGuardsWithFilters(userInfo models.UserInfo, page, pageSize int, filter *models.WireGuardEntity, keyword string) ([]*models.WireGuard, error) {
	if page < 1 || pageSize < 1 {
		return nil, fmt.Errorf("invalid page or page size")
	}
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()
	var list []*models.WireGuard
	offset := (page - 1) * pageSize

	scoped := applyWireGuardReadFilters(db.Model(&models.WireGuard{}), userInfo, filter, keyword).
		Preload("AdvertisedEndpoints", ownedEndpointAssociation(userInfo)).
		Preload("Network", ownedWireGuardAssociation(userInfo)).
		Preload("AccessPoint", ownedWireGuardAssociation(userInfo))
	if err := scoped.Order("wireguards.id ASC").Offset(offset).Limit(pageSize).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (q *wireGuardQuery) AdminListWireGuardsWithAgentID(agentID string) ([]*models.WireGuard, error) {
	if agentID == "" {
		return nil, nil
	}
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()
	var list []*models.WireGuard
	if err := db.Where(&models.WireGuard{WireGuardEntity: &models.WireGuardEntity{AgentID: &agentID}}).
		Preload("AdvertisedEndpoints").Preload("Network").Preload("AccessPoint").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (q *wireGuardQuery) AdminListWireGuardsWithNetworkIDs(networkIDs []uint) ([]*models.WireGuard, error) {
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()
	var list []*models.WireGuard
	if err := db.Where("network_id IN ?", networkIDs).
		Preload("AdvertisedEndpoints").Preload("Network").Preload("AccessPoint").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (q *wireGuardQuery) CountWireGuardsWithFilters(userInfo models.UserInfo, filter *models.WireGuardEntity, keyword string) (int64, error) {
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()
	var count int64
	base := applyWireGuardReadFilters(db.Model(&models.WireGuard{}), userInfo, filter, keyword)
	if err := base.Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

func ownedWireGuardAssociation(userInfo models.UserInfo) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		return db.Where("user_id = ? AND tenant_id = ?", userInfo.GetUserID(), userInfo.GetTenantID())
	}
}

func applyWireGuardReadFilters(db *gorm.DB, userInfo models.UserInfo, filter *models.WireGuardEntity, keyword string) *gorm.DB {
	db = db.Where("wireguards.user_id = ? AND wireguards.tenant_id = ?", userInfo.GetUserID(), userInfo.GetTenantID())
	if filter != nil {
		if filter.AgentID != nil && *filter.AgentID != "" {
			db = db.Where("wireguards.agent_id = ?", *filter.AgentID)
		}
		if filter.NetworkID != 0 {
			db = db.Where("wireguards.network_id = ?", filter.NetworkID)
		}
	}
	if len(keyword) > 0 {
		// behavior change: keyword includes readable names and treats LIKE metacharacters as literal text.
		like := literalLikePattern(keyword)
		tagsColumn := "wireguards.tags"
		if db.Dialector.Name() == "sqlite" {
			tagsColumn = "CAST(wireguards.tags AS TEXT)"
		}
		db = db.Where(fmt.Sprintf(`wireguards.display_name LIKE ? ESCAPE '!' OR wireguards.name LIKE ? ESCAPE '!' OR wireguards.local_address LIKE ? ESCAPE '!' OR
			wireguards.agent_id LIKE ? ESCAPE '!' OR %s LIKE ? ESCAPE '!' OR EXISTS (
				SELECT 1 FROM networks
				WHERE networks.id = wireguards.network_id
					AND networks.user_id = wireguards.user_id
					AND networks.tenant_id = wireguards.tenant_id
					AND networks.deleted_at IS NULL
					AND networks.name LIKE ? ESCAPE '!'
			)`, tagsColumn), like, like, like, like, like, like)
	}
	return db
}

func (q *wireGuardQuery) CountWireGuardsByAccessPointWGID(userInfo models.UserInfo, apID uint) (int64, error) {
	if apID == 0 {
		return 0, fmt.Errorf("invalid access point id")
	}
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()
	var count int64
	if err := db.Model(&models.WireGuard{}).
		Where(&models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
			UserId:   uint32(userInfo.GetUserID()),
			TenantId: uint32(userInfo.GetTenantID()),
		}}).
		Where("access_point_wg_id = ?", apID).
		Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}
