package wg

import (
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// WithResourceUUIDs 在管理 API 边界按属主解析公开 UUID，内部处理与节点协议继续使用数字编号。
func WithResourceUUIDs[Request proto.Message, Response proto.Message](handler func(*app.Context, Request) (Response, error)) func(*app.Context, Request) (Response, error) {
	return func(ctx *app.Context, request Request) (Response, error) {
		if err := resolveResourceUUIDs(ctx, request); err != nil {
			var response Response
			return response, err
		}
		return handler(ctx, request)
	}
}

func resolveResourceUUIDField(ctx *app.Context, request proto.Message, table string, uuidField, idField protoreflect.Name) error {
	message := request.ProtoReflect()
	if !message.IsValid() {
		return nil
	}
	field := message.Descriptor().Fields().ByName(uuidField)
	resourceUUID := message.Get(field).String()
	if resourceUUID == "" {
		return nil
	}
	id, err := dao.NewQuery(ctx).GetWireGuardResourceIDByUUID(common.GetUserInfo(ctx), table, resourceUUID)
	if err != nil {
		return err
	}
	message.Set(message.Descriptor().Fields().ByName(idField), protoreflect.ValueOfUint32(id))
	return nil
}

func resolveInterfaceUUIDs(ctx *app.Context, config *pb.WireGuardConfig) error {
	if config == nil {
		return nil
	}
	for _, reference := range []struct {
		table              string
		uuidField, idField protoreflect.Name
	}{
		{"wireguards", "uuid", "id"},
		{"networks", "network_uuid", "network_id"},
		{"wireguards", "access_point_uuid", "access_point_wg_id"},
	} {
		if err := resolveResourceUUIDField(ctx, config, reference.table, reference.uuidField, reference.idField); err != nil {
			return err
		}
	}
	for _, endpoint := range config.GetAdvertisedEndpoints() {
		if err := resolveEndpointUUIDs(ctx, endpoint); err != nil {
			return err
		}
	}
	return nil
}

func resolveEndpointUUIDs(ctx *app.Context, endpoint *pb.Endpoint) error {
	if endpoint == nil {
		return nil
	}
	if err := resolveResourceUUIDField(ctx, endpoint, "endpoints", "uuid", "id"); err != nil {
		return err
	}
	return resolveResourceUUIDField(ctx, endpoint, "wireguards", "wireguard_uuid", "wireguard_id")
}

func resolveLinkUUIDs(ctx *app.Context, link *pb.WireGuardLink) error {
	if link == nil {
		return nil
	}
	for _, reference := range []struct {
		table              string
		uuidField, idField protoreflect.Name
	}{
		{"wireguard_links", "uuid", "id"},
		{"wireguards", "from_wireguard_uuid", "from_wireguard_id"},
		{"wireguards", "to_wireguard_uuid", "to_wireguard_id"},
	} {
		if err := resolveResourceUUIDField(ctx, link, reference.table, reference.uuidField, reference.idField); err != nil {
			return err
		}
	}
	return resolveEndpointUUIDs(ctx, link.GetToEndpoint())
}

func resolveResourceUUIDs(ctx *app.Context, request proto.Message) error {
	switch req := request.(type) {
	case *pb.GetNetworkRequest, *pb.DeleteNetworkRequest, *pb.GetNetworkTopologyRequest:
		return resolveResourceUUIDField(ctx, request, "networks", "uuid", "id")
	case *pb.ListWireGuardsRequest, *pb.ListWireGuardLinksRequest, *pb.ListRouteEventsRequest, *pb.GetNextAddressRequest:
		return resolveResourceUUIDField(ctx, request, "networks", "network_uuid", "network_id")
	case *pb.GetWireGuardRequest, *pb.DeleteWireGuardRequest, *pb.RestartWireGuardRequest, *pb.GetWireGuardRuntimeInfoRequest:
		return resolveResourceUUIDField(ctx, request, "wireguards", "uuid", "id")
	case *pb.ListEndpointsRequest, *pb.GetExternalDeviceConfRequest, *pb.RotateWireGuardKeyRequest:
		return resolveResourceUUIDField(ctx, request, "wireguards", "wireguard_uuid", "wireguard_id")
	case *pb.GetEndpointRequest, *pb.DeleteEndpointRequest:
		return resolveResourceUUIDField(ctx, request, "endpoints", "uuid", "id")
	case *pb.GetWireGuardLinkRequest, *pb.DeleteWireGuardLinkRequest:
		return resolveResourceUUIDField(ctx, request, "wireguard_links", "uuid", "id")
	case *pb.UpdateNetworkRequest:
		return resolveResourceUUIDField(ctx, req.GetNetwork(), "networks", "uuid", "id")
	case *pb.CreateWireGuardRequest:
		return resolveInterfaceUUIDs(ctx, req.GetWireguardConfig())
	case *pb.UpdateWireGuardRequest:
		return resolveInterfaceUUIDs(ctx, req.GetWireguardConfig())
	case *pb.CreateEndpointRequest:
		return resolveEndpointUUIDs(ctx, req.GetEndpoint())
	case *pb.UpdateEndpointRequest:
		return resolveEndpointUUIDs(ctx, req.GetEndpoint())
	case *pb.CreateWireGuardLinkRequest:
		return resolveLinkUUIDs(ctx, req.GetWireguardLink())
	case *pb.UpdateWireGuardLinkRequest:
		return resolveLinkUUIDs(ctx, req.GetWireguardLink())
	case *pb.DiagnoseNetworkRequest:
		if err := resolveResourceUUIDField(ctx, req, "networks", "network_uuid", "network_id"); err != nil {
			return err
		}
		if err := resolveResourceUUIDField(ctx, req, "wireguards", "src_wireguard_uuid", "src_wireguard_id"); err != nil {
			return err
		}
		return resolveResourceUUIDField(ctx, req, "wireguards", "dst_wireguard_uuid", "dst_wireguard_id")
	}
	return nil
}
