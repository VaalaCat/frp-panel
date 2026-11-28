package dao

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	frpnative "github.com/fatedier/frp/pkg/config"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/google/uuid"
	"github.com/samber/lo"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type FRPServicePlacement struct {
	AgentID     string
	FRPServerID string
	ConnectURL  *string
	WorkerID    string
}
type FRPServiceChange struct {
	AgentID  string
	ClientID string
	Version  int64
	Deleted  bool
}
type FRPServiceMutationResult struct {
	Proxy   *models.FRPClientProxy
	Client  *models.FRPClient
	Changes []FRPServiceChange
}

func serviceSourceProxy(source frpconfig.ProxySource) (*models.FRPClientProxy, error) {
	inspected := frpconfig.InspectProxySource(source)
	if len(inspected.Validation.BlockingErrors) > 0 {
		return nil, fmt.Errorf("invalid service config: %s", strings.Join(inspected.Validation.BlockingErrors, "; "))
	}
	return &models.FRPClientProxy{Name: inspected.Name, ProxyType: inspected.ProxyType, RawConfig: bytes.Clone(source.Raw), ConfigFormat: source.Format}, nil
}

func ownedService(tx *gorm.DB, user models.UserInfo, id string) (*models.FRPClientProxy, *models.FRPClient, error) {
	if user == nil || !user.Valid() || id == "" {
		return nil, nil, fmt.Errorf("invalid service query")
	}
	proxy := &models.FRPClientProxy{}
	if err := tx.Where("tenant_id = ? AND frp_client_proxy_id = ?", user.GetTenantID(), id).First(proxy).Error; err != nil {
		return nil, nil, err
	}
	client := &models.FRPClient{}
	if err := tx.Where("tenant_id = ? AND owner_user_id = ? AND frp_client_id = ?", user.GetTenantID(), user.GetUserID(), proxy.FRPClientID).First(client).Error; err != nil {
		return nil, nil, err
	}
	// 与 structuredFRPServices 同一定义：结构化配置连接器上的代理都是服务，连接器没有节点或网关也一样。
	if client.ConfigMode != models.FRPConfigModeStructured {
		return nil, nil, gorm.ErrRecordNotFound
	}
	return proxy, client, nil
}

func (q *frpClientQueryImpl) GetFRPService(user models.UserInfo, id string) (*models.FRPClientProxy, *models.FRPClient, error) {
	var proxy *models.FRPClientProxy
	var client *models.FRPClient
	err := q.db().WithContext(requestDBContext(q.ctx)).Transaction(func(tx *gorm.DB) error {
		var err error
		proxy, client, err = ownedService(tx, user, id)
		return err
	})
	return proxy, client, err
}

func selectServiceClient(tx *gorm.DB, user models.UserInfo, placement FRPServicePlacement) (*models.FRPClient, bool, error) {
	if user == nil || !user.Valid() || placement.AgentID == "" || placement.FRPServerID == "" {
		return nil, false, fmt.Errorf("node and public entry are required")
	}
	if placement.ConnectURL != nil && *placement.ConnectURL == "" {
		return nil, false, fmt.Errorf("connection address cannot be empty")
	}
	agent := &models.Agent{}
	if err := tx.Where("tenant_id = ? AND owner_user_id = ? AND agent_id = ?", user.GetTenantID(), user.GetUserID(), placement.AgentID).First(agent).Error; err != nil {
		return nil, false, err
	}
	server := &models.FRPServer{}
	if err := tx.Where("tenant_id = ? AND owner_user_id = ? AND frp_server_id = ?", user.GetTenantID(), user.GetUserID(), placement.FRPServerID).First(server).Error; err != nil {
		return nil, false, err
	}
	var owner *models.UserEntity
	if server.PlatformAuth {
		owner = &models.UserEntity{}
		if err := tx.Table("users").Where("user_id = ? AND tenant_id = ? AND deleted_at IS NULL", user.GetUserID(), user.GetTenantID()).First(owner).Error; err != nil {
			return nil, false, err
		}
	}
	candidates := []*models.FRPClient{}
	if err := tx.Where("tenant_id = ? AND owner_user_id = ? AND agent_id = ? AND frp_server_id = ? AND config_mode = ? AND created_by_service = ?", user.GetTenantID(), user.GetUserID(), placement.AgentID, placement.FRPServerID, models.FRPConfigModeStructured, true).Order("frp_client_id ASC").Find(&candidates).Error; err != nil {
		return nil, false, err
	}
	for _, candidate := range candidates {
		expected, err := frpconfig.BindClientServer(v1.ClientCommonConfig{LoginFailExit: lo.ToPtr(false)}, server, owner, candidate.FRPClientID, lo.FromPtr(placement.ConnectURL))
		if err != nil {
			return nil, false, err
		}
		actualJSON, err := json.Marshal(candidate.CommonConfig.Data())
		if err != nil {
			return nil, false, err
		}
		expectedJSON, err := json.Marshal(expected)
		if err != nil {
			return nil, false, err
		}
		if bytes.Equal(actualJSON, expectedJSON) {
			return candidate, false, nil
		}
	}
	id := uuid.NewString()
	config, err := frpconfig.BindClientServer(v1.ClientCommonConfig{LoginFailExit: lo.ToPtr(false)}, server, owner, id, lo.FromPtr(placement.ConnectURL))
	if err != nil {
		return nil, false, err
	}
	var clientCount int64
	if err := tx.Model(&models.FRPClient{}).
		Where("tenant_id = ? AND owner_user_id = ? AND agent_id = ? AND created_by_service = ?",
			user.GetTenantID(), user.GetUserID(), placement.AgentID, true).
		Count(&clientCount).Error; err != nil {
		return nil, false, err
	}
	client := &models.FRPClient{
		FRPClientID: id,
		Name:        models.FRPServiceClientName(agent.Name, clientCount+1),
		TenantID:    user.GetTenantID(), OwnerUserID: user.GetUserID(),
		AgentID: lo.ToPtr(placement.AgentID), FRPServerID: lo.ToPtr(placement.FRPServerID),
		ConfigMode: models.FRPConfigModeStructured, CommonConfig: datatypes.NewJSONType(config),
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
		Version:      1, CreatedByService: true,
	}
	if err := client.Validate(); err != nil {
		return nil, false, err
	}
	if err := tx.Omit("Agent", "FRPServer").Create(client).Error; err != nil {
		return nil, false, err
	}
	return client, true, nil
}

func serviceChange(client *models.FRPClient, deleted bool) FRPServiceChange {
	agentID := ""
	if client.AgentID != nil {
		agentID = *client.AgentID
	}
	return FRPServiceChange{AgentID: agentID, ClientID: client.FRPClientID, Version: client.Version, Deleted: deleted}
}

func (m *frpClientMutationImpl) CreateFRPService(user models.UserInfo, placement FRPServicePlacement, source frpconfig.ProxySource, publicURL string) (*FRPServiceMutationResult, error) {
	proxy, err := serviceSourceProxy(source)
	if err != nil {
		return nil, err
	}
	proxy.PublicURL = publicURL
	if err := frpconfig.ValidateServiceAccessURL(proxy.PublicURL, proxy.ProxyType); err != nil {
		return nil, err
	}
	result := &FRPServiceMutationResult{Proxy: proxy}
	err = m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx)).Transaction(func(tx *gorm.DB) error {
		client, created, err := selectServiceClient(tx, user, placement)
		if err != nil {
			return err
		}
		if !created {
			if err := advanceStructuredFRPClientVersion(tx, user, client.FRPClientID, client.Version); err != nil {
				return err
			}
			client.Version++
		}
		proxy.FRPClientProxyID = uuid.NewString()
		proxy.TenantID = user.GetTenantID()
		proxy.FRPClientID = client.FRPClientID
		if placement.WorkerID != "" {
			proxy.WorkerID = &placement.WorkerID
			if err := requireWorkerIngressFree(tx, user.GetTenantID(), client.FRPClientID, placement.WorkerID, proxy.FRPClientProxyID); err != nil {
				return err
			}
			if err := setWorkerIngressConfig(tx, user, client.FRPClientID, proxy); err != nil {
				return err
			}
		}
		if err := validateServiceListeners(tx, user, proxy, client); err != nil {
			return err
		}
		if err := tx.Create(proxy).Error; err != nil {
			return err
		}
		result.Client, err = validateFRPClientAggregate(tx, user, client.FRPClientID)
		if err != nil {
			return err
		}
		result.Changes = []FRPServiceChange{serviceChange(result.Client, false)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (m *frpClientMutationImpl) UpdateFRPService(user models.UserInfo, parentID, id string, version int64, placement *FRPServicePlacement, source *frpconfig.ProxySource, stopped *bool, publicURL *string) (*FRPServiceMutationResult, error) {
	return m.mutateFRPService(user, parentID, id, version, placement, source, stopped, publicURL, false)
}
func (m *frpClientMutationImpl) DeleteFRPService(user models.UserInfo, parentID, id string, version int64) (*FRPServiceMutationResult, error) {
	return m.mutateFRPService(user, parentID, id, version, nil, nil, nil, nil, true)
}
func (m *frpClientMutationImpl) mutateFRPService(user models.UserInfo, parentID, id string, version int64, placement *FRPServicePlacement, source *frpconfig.ProxySource, stopped *bool, publicURL *string, remove bool) (*FRPServiceMutationResult, error) {
	if user == nil || !user.Valid() || parentID == "" || id == "" || version < 1 {
		return nil, fmt.Errorf("invalid service mutation")
	}
	result := &FRPServiceMutationResult{}
	err := m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx)).Transaction(func(tx *gorm.DB) error {
		proxy, old, err := ownedService(tx, user, id)
		if err != nil {
			return err
		}
		if old.FRPClientID != parentID || old.Version != version {
			return ErrFRPClientVersionConflict
		}
		oldName := proxy.Name
		next := old
		created := false
		if placement != nil && placement.ConnectURL != nil {
			server := &models.FRPServer{}
			if err := tx.Where("tenant_id = ? AND owner_user_id = ? AND frp_server_id = ?", user.GetTenantID(), user.GetUserID(), placement.FRPServerID).First(server).Error; err != nil {
				return err
			}
			if *placement.ConnectURL == "" {
				return fmt.Errorf("connection address cannot be empty")
			}
			if _, err := server.ConnectionURL(*placement.ConnectURL); err != nil {
				return err
			}
		}
		if placement != nil && (placement.AgentID != lo.FromPtr(old.AgentID) || placement.FRPServerID != lo.FromPtr(old.FRPServerID) || (placement.ConnectURL != nil && *placement.ConnectURL != frpconfig.ClientServerURL(old.CommonConfig.Data()))) {
			next, created, err = selectServiceClient(tx, user, *placement)
			if err != nil {
				return err
			}
		}
		if source != nil {
			replacement, err := serviceSourceProxy(*source)
			if err != nil {
				return err
			}
			proxy.Name, proxy.ProxyType, proxy.RawConfig, proxy.ConfigFormat = replacement.Name, replacement.ProxyType, replacement.RawConfig, replacement.ConfigFormat
			proxy.TypedConfig = datatypes.NewJSONType(models.FRPClientProxyConfig{})
		}
		if stopped != nil {
			proxy.Stopped = *stopped
		}
		parents := []*models.FRPClient{old}
		if next.FRPClientID != old.FRPClientID && !created {
			parents = append(parents, next)
		}
		slices.SortFunc(parents, func(a, b *models.FRPClient) int { return strings.Compare(a.FRPClientID, b.FRPClientID) })
		// 父版本 CAS 按稳定顺序取得数据库写锁，再修改成员。
		for _, parent := range parents {
			if err := advanceStructuredFRPClientVersion(tx, user, parent.FRPClientID, parent.Version); err != nil {
				return err
			}
			parent.Version++
		}
		if !remove {
			current := &models.FRPClientProxy{}
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("public_url").Where("tenant_id = ? AND frp_client_proxy_id = ?", user.GetTenantID(), id).First(current).Error; err != nil {
				return err
			}
			proxy.PublicURL = current.PublicURL
			if publicURL != nil {
				proxy.PublicURL = *publicURL
			}
			if err := frpconfig.ValidateServiceAccessURL(proxy.PublicURL, proxy.ProxyType); err != nil {
				return err
			}
		}
		proxy.FRPClientID = next.FRPClientID
		if remove {
			if err := tx.Where("tenant_id = ? AND frp_client_proxy_id = ?", user.GetTenantID(), id).Delete(&models.FRPClientProxy{}).Error; err != nil {
				return err
			}
		} else {
			if proxy.WorkerID != nil {
				if next.FRPClientID != old.FRPClientID {
					if err := requireWorkerIngressFree(tx, user.GetTenantID(), next.FRPClientID, *proxy.WorkerID, id); err != nil {
						return err
					}
				}
				if err := setWorkerIngressConfig(tx, user, next.FRPClientID, proxy); err != nil {
					return err
				}
			}
			if err := updateServiceStart(tx, user, old, oldName, proxy.Name, old.FRPClientID != next.FRPClientID); err != nil {
				return err
			}
			if err := validateServiceListeners(tx, user, proxy, next); err != nil {
				return err
			}
			updates := map[string]any{
				"frp_client_id": next.FRPClientID, "name": proxy.Name, "proxy_type": proxy.ProxyType,
				"typed_config": proxy.TypedConfig, "raw_config": proxy.RawConfig, "config_format": proxy.ConfigFormat, "stopped": proxy.Stopped,
			}
			if publicURL != nil {
				updates["public_url"] = proxy.PublicURL
			}
			if err := tx.Model(&models.FRPClientProxy{}).Where("tenant_id = ? AND frp_client_proxy_id = ?", user.GetTenantID(), id).Updates(updates).Error; err != nil {
				return err
			}
		}
		if remove {
			if err := updateServiceStart(tx, user, old, oldName, proxy.Name, true); err != nil {
				return err
			}
		}
		result.Proxy, result.Client = proxy, next
		for _, parent := range []*models.FRPClient{old, next} {
			if parent == next && old.FRPClientID == next.FRPClientID && len(result.Changes) > 0 {
				continue
			}
			if _, err := validateFRPClientAggregate(tx, user, parent.FRPClientID); err != nil {
				return err
			}
			deleted := false
			if parent == old && (remove || old.FRPClientID != next.FRPClientID) {
				deleted, err = reclaimServiceClient(tx, user, old)
				if err != nil {
					return err
				}
			}
			result.Changes = append(result.Changes, serviceChange(parent, deleted))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// 服务改名同步选择列表；删掉最后一个选中服务时保持空选择，避免启动未选中的成员。
func updateServiceStart(tx *gorm.DB, user models.UserInfo, client *models.FRPClient, oldName, newName string, remove bool) error {
	common := client.CommonConfig.Data()
	if len(common.Start) == 0 || !slices.Contains(common.Start, oldName) {
		return nil
	}
	start := make([]string, 0, len(common.Start))
	for _, name := range common.Start {
		if name != oldName {
			start = append(start, name)
		} else if !remove {
			start = append(start, newName)
		}
	}
	if remove && len(start) == 0 {
		var count int64
		for _, model := range []any{&models.FRPClientProxy{}, &models.FRPClientVisitor{}} {
			var members int64
			if err := tx.Model(model).Where("tenant_id = ? AND frp_client_id = ?", user.GetTenantID(), client.FRPClientID).Count(&members).Error; err != nil {
				return err
			}
			count += members
		}
		// FRP 空 Start 表示全部运行；保留已移除的选择名表示当前没有匹配成员。
		if count > 0 {
			start = common.Start
		}
	}
	common.Start = start
	client.CommonConfig = datatypes.NewJSONType(common)
	return tx.Model(&models.FRPClient{}).Where("tenant_id = ? AND frp_client_id = ?", user.GetTenantID(), client.FRPClientID).Update("common_config", client.CommonConfig).Error
}

func reclaimServiceClient(tx *gorm.DB, user models.UserInfo, client *models.FRPClient) (bool, error) {
	if !client.CreatedByService {
		return false, nil
	}
	for _, model := range []any{&models.FRPClientProxy{}, &models.FRPClientVisitor{}} {
		var count int64
		if err := tx.Model(model).Where("tenant_id = ? AND frp_client_id = ?", user.GetTenantID(), client.FRPClientID).Count(&count).Error; err != nil {
			return false, err
		}
		if count > 0 {
			return false, nil
		}
	}
	deletion := tx.Where("tenant_id = ? AND owner_user_id = ? AND frp_client_id = ? AND version = ?", user.GetTenantID(), user.GetUserID(), client.FRPClientID, client.Version).Delete(&models.FRPClient{})
	if deletion.Error != nil {
		return false, deletion.Error
	}
	if deletion.RowsAffected != 1 {
		return false, ErrFRPClientVersionConflict
	}
	return true, nil
}

func serviceProxyView(proxy *models.FRPClientProxy) map[string]json.RawMessage {
	var raw []byte
	if len(proxy.RawConfig) > 0 {
		raw = frpconfig.InspectProxySource(frpconfig.ProxySource{Raw: proxy.RawConfig, Format: proxy.ConfigFormat}).ProxyJSON
	} else {
		raw, _ = json.Marshal(proxy.TypedConfig.Data())
	}
	var view map[string]json.RawMessage
	if json.Unmarshal(raw, &view) != nil {
		return nil
	}
	return view
}
func listenerPort(view map[string]json.RawMessage, key string) int {
	var port int
	if json.Unmarshal(view[key], &port) != nil {
		return 0
	}
	return port
}
func listenerString(view map[string]json.RawMessage, key string) string {
	var value string
	_ = json.Unmarshal(view[key], &value)
	return value
}
func sameListenerGroup(a, b map[string]json.RawMessage) bool {
	var one, two map[string]json.RawMessage
	_ = json.Unmarshal(a["loadBalancer"], &one)
	_ = json.Unmarshal(b["loadBalancer"], &two)
	group := listenerString(one, "group")
	return group != "" && group == listenerString(two, "group") && listenerString(one, "groupKey") == listenerString(two, "groupKey")
}
func serviceDomains(view map[string]json.RawMessage, subDomainHost string) []string {
	var domains []string
	_ = json.Unmarshal(view["customDomains"], &domains)
	for i, domain := range domains {
		if !strings.Contains(domain, "{{") {
			domains[i] = strings.ToLower(domain)
		} else {
			domains[i] = ""
		}
	}
	if subdomain := listenerString(view, "subdomain"); subdomain != "" && !strings.Contains(subdomain, "{{") && subDomainHost != "" {
		domains = append(domains, strings.ToLower(subdomain+"."+subDomainHost))
	}
	return slices.DeleteFunc(domains, func(domain string) bool { return domain == "" })
}
func serviceLocations(view map[string]json.RawMessage) []string {
	var locations []string
	_ = json.Unmarshal(view["locations"], &locations)
	if len(locations) == 0 {
		locations = []string{""}
	}
	return locations
}
func validateServiceListeners(tx *gorm.DB, user models.UserInfo, proxy *models.FRPClientProxy, client *models.FRPClient) error {
	if proxy.Stopped || client.FRPServerID == nil || (len(client.CommonConfig.Data().Start) > 0 && !slices.Contains(client.CommonConfig.Data().Start, proxy.Name)) {
		return nil
	}
	view := serviceProxyView(proxy)
	if view == nil {
		return nil
	} // Node-dependent fields remain runtime diagnostics.
	server := &models.FRPServer{}
	if err := tx.Where("tenant_id = ? AND owner_user_id = ? AND frp_server_id = ?", user.GetTenantID(), user.GetUserID(), *client.FRPServerID).First(server).Error; err != nil {
		return err
	}
	config := server.ServerConfig.Data()
	knownConfig := server.ConfigMode == models.FRPConfigModeStructured
	if server.ConfigMode == models.FRPConfigModeRaw && !strings.Contains(string(server.RawConfig), "{{") {
		knownConfig = frpnative.LoadConfigure(server.RawConfig, &config, true) == nil
	}
	if knownConfig && (proxy.ProxyType == "tcp" || proxy.ProxyType == "udp") {
		port := listenerPort(view, "remotePort")
		if port > 0 && len(config.AllowPorts) > 0 {
			allowed := false
			for _, rangeSpec := range config.AllowPorts {
				if port == rangeSpec.Single || (rangeSpec.Start <= port && port <= rangeSpec.End) {
					allowed = true
					break
				}
			}
			if !allowed {
				return fmt.Errorf("service port is outside the public entry's allowed ports")
			}
		}
		// Only block collisions when proxy and control listeners use the same address.
		bind := config.ProxyBindAddr
		if bind == "" {
			bind = config.BindAddr
		}
		if bind == "" {
			bind = "0.0.0.0"
		}
		controlBind := config.BindAddr
		if controlBind == "" {
			controlBind = "0.0.0.0"
		}
		if proxy.ProxyType == "tcp" && port > 0 && ((listenersOverlap(bind, controlBind) && (port == config.BindPort || port == config.SSHTunnelGateway.BindPort)) || (port == config.WebServer.Port && listenersOverlap(bind, config.WebServer.Addr)) || port == config.VhostHTTPPort || port == config.VhostHTTPSPort || port == config.TCPMuxHTTPConnectPort) {
			return fmt.Errorf("service port conflicts with a public entry listener")
		}
		if proxy.ProxyType == "udp" && port > 0 && listenersOverlap(bind, controlBind) && (port == config.KCPBindPort || port == config.QUICBindPort) {
			return fmt.Errorf("service port conflicts with a public entry UDP listener")
		}
	}
	var group map[string]json.RawMessage
	_ = json.Unmarshal(view["loadBalancer"], &group)
	groupName := listenerString(group, "group")
	if proxy.ProxyType == "http" && groupName != "" && !strings.Contains(groupName, "{{") {
		domains := serviceDomains(view, config.SubDomainHost)
		locations := slices.DeleteFunc(serviceLocations(view), func(location string) bool { return strings.Contains(location, "{{") })
		if len(domains) > 1 || len(locations) > 1 {
			return fmt.Errorf("HTTP load balancing group requires one domain and route")
		}
	}
	peers := []*models.FRPClientProxy{}
	if err := tx.Model(&models.FRPClientProxy{}).Select("frp_client_proxies.*").Joins("JOIN frp_clients ON frp_clients.frp_client_id = frp_client_proxies.frp_client_id AND frp_clients.tenant_id = frp_client_proxies.tenant_id").Where("frp_clients.tenant_id = ? AND frp_clients.owner_user_id = ? AND frp_clients.frp_server_id = ? AND frp_client_proxies.frp_client_proxy_id <> ? AND frp_client_proxies.stopped = ?", user.GetTenantID(), user.GetUserID(), *client.FRPServerID, proxy.FRPClientProxyID, false).Find(&peers).Error; err != nil {
		return err
	}
	for _, peer := range peers {
		other := serviceProxyView(peer)
		if other == nil {
			continue
		}
		parent := &models.FRPClient{}
		if err := tx.Where("tenant_id = ? AND frp_client_id = ?", user.GetTenantID(), peer.FRPClientID).First(parent).Error; err != nil {
			return err
		}
		if len(parent.CommonConfig.Data().Start) > 0 && !slices.Contains(parent.CommonConfig.Data().Start, peer.Name) {
			continue
		}
		name, otherName := completedServiceName(client.CommonConfig.Data().User, proxy.Name), completedServiceName(parent.CommonConfig.Data().User, peer.Name)
		if !strings.Contains(name, "{{") && name == otherName {
			return fmt.Errorf("service name is already used on this public entry")
		}
		if peer.ProxyType != proxy.ProxyType {
			continue
		}
		if err := validateServiceListenerGroup(view, other, proxy.ProxyType, config.SubDomainHost); err != nil {
			return err
		}
		if proxy.ProxyType == "tcp" || proxy.ProxyType == "udp" {
			port := listenerPort(view, "remotePort")
			if port > 0 && port == listenerPort(other, "remotePort") && !(proxy.ProxyType == "tcp" && sameListenerGroup(view, other)) {
				return fmt.Errorf("service port is already used on this public entry")
			}
		}
		// HTTPS 按 SNI 域名配对，没有 HTTP 路径或用户区分。
		if proxy.ProxyType == "https" {
			for _, domain := range serviceDomains(view, config.SubDomainHost) {
				if slices.Contains(serviceDomains(other, config.SubDomainHost), domain) {
					return fmt.Errorf("HTTPS domain is already used on this entry")
				}
			}
		}

		if proxy.ProxyType == "http" && !strings.Contains(listenerString(view, "routeByHTTPUser"), "{{") && listenerString(view, "routeByHTTPUser") == listenerString(other, "routeByHTTPUser") && !sameListenerGroup(view, other) {
			for _, domain := range serviceDomains(view, config.SubDomainHost) {
				if slices.Contains(serviceDomains(other, config.SubDomainHost), domain) {
					for _, location := range serviceLocations(view) {
						if !strings.Contains(location, "{{") && slices.Contains(serviceLocations(other), location) {
							return fmt.Errorf("HTTP route is already used on this public entry")
						}
					}
				}
			}
		}
	}
	return nil
}

func listenersOverlap(a, b string) bool {
	if a == b {
		return true
	}
	one, errOne := netip.ParseAddr(a)
	two, errTwo := netip.ParseAddr(b)
	return errOne == nil && errTwo == nil && one.Is4() == two.Is4() && (one.IsUnspecified() || two.IsUnspecified())
}

func validateServiceListenerGroup(a, b map[string]json.RawMessage, protocol, subDomainHost string) error {
	var one, two map[string]json.RawMessage
	_ = json.Unmarshal(a["loadBalancer"], &one)
	_ = json.Unmarshal(b["loadBalancer"], &two)
	group := listenerString(one, "group")
	if group == "" || strings.Contains(group, "{{") || group != listenerString(two, "group") || (protocol != "tcp" && protocol != "http") {
		return nil
	}
	if key := listenerString(one, "groupKey"); !strings.Contains(key, "{{") && !strings.Contains(listenerString(two, "groupKey"), "{{") && key != listenerString(two, "groupKey") {
		return fmt.Errorf("load balancing group credentials differ")
	}
	if protocol == "tcp" {
		p, q := listenerPort(a, "remotePort"), listenerPort(b, "remotePort")
		if p > 0 && q > 0 && p != q {
			return fmt.Errorf("load balancing group ports differ")
		}
	} else {
		domains, otherDomains := serviceDomains(a, subDomainHost), serviceDomains(b, subDomainHost)
		locations, otherLocations := serviceLocations(a), serviceLocations(b)
		if len(domains) > 0 && len(otherDomains) > 0 && !slices.Equal(domains, otherDomains) {
			return fmt.Errorf("load balancing group domains differ")
		}
		if !strings.Contains(string(a["locations"]), "{{") && !strings.Contains(string(b["locations"]), "{{") && !slices.Equal(locations, otherLocations) {
			return fmt.Errorf("load balancing group routes differ")
		}
		user, otherUser := listenerString(a, "routeByHTTPUser"), listenerString(b, "routeByHTTPUser")
		if !strings.Contains(user, "{{") && !strings.Contains(otherUser, "{{") && user != otherUser {
			return fmt.Errorf("load balancing group users differ")
		}
	}
	return nil
}

func completedServiceName(user, name string) string {
	if user != "" {
		return user + "." + name
	}
	return name
}

func (q *frpClientQueryImpl) CountFRPServicesByClient(user models.UserInfo, ids []string) (map[string]int64, error) {
	return countFRPServices(q.db().WithContext(requestDBContext(q.ctx)), user, ids, "frp_client_id")
}
func (q *frpServerQueryImpl) CountFRPServicesByServer(user models.UserInfo, ids []string) (map[string]int64, error) {
	return countFRPServices(q.db().WithContext(requestDBContext(q.ctx)), user, ids, "frp_server_id")
}

// 服务 = 结构化配置连接器上的代理，不限协议，也不要求连接器有节点或登记网关。
// 列表与数量采用同一服务范围，包含停用服务和 Worker 入口；原文配置连接器的代理由配置文件管理，不算服务。
func structuredFRPServices(db *gorm.DB) *gorm.DB {
	return db.Where("frp_clients.config_mode = ?", models.FRPConfigModeStructured)
}
func countFRPServices(db *gorm.DB, user models.UserInfo, ids []string, column string) (map[string]int64, error) {
	if user == nil || !user.Valid() {
		return nil, fmt.Errorf("invalid service count owner")
	}
	counts := make(map[string]int64, len(ids))
	for _, id := range ids {
		counts[id] = 0
	}
	if len(ids) == 0 {
		return counts, nil
	}
	var rows []struct {
		ID    string
		Count int64
	}
	key := "frp_clients." + column
	query := db.Model(&models.FRPClientProxy{}).
		Joins("JOIN frp_clients ON frp_clients.frp_client_id = frp_client_proxies.frp_client_id AND frp_clients.tenant_id = frp_client_proxies.tenant_id").
		Where("frp_clients.tenant_id = ? AND frp_clients.owner_user_id = ?", user.GetTenantID(), user.GetUserID()).
		Scopes(structuredFRPServices).Where(key+" IN ?", ids).Select(key + " AS id, COUNT(*) AS count").Group(key)
	if err := query.Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		counts[row.ID] = row.Count
	}
	return counts, nil
}
