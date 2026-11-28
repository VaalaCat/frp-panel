package wg

import (
	"errors"
	"fmt"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	wgsvc "github.com/VaalaCat/frp-panel/services/wg"
)

// validateLinkTransport 拒绝把 ws endpoint 强指到 kernel 后端或 external 节点(spec §11:创建/更新时校验拒绝)
func validateLinkTransport(from, to *models.WireGuard, toEndpoint *models.Endpoint) error {
	if toEndpoint == nil {
		return nil
	}
	if wgsvc.EndpointTransportName(toEndpoint) != defs.TransportWS {
		return nil
	}
	for _, w := range []*models.WireGuard{from, to} {
		if w == nil || w.WireGuardEntity == nil {
			continue
		}
		if w.BackendType == defs.WGBackendKernel {
			return fmt.Errorf("wireguard %d uses kernel backend which does not support ws transport", w.ID)
		}
		if w.MemberKind == defs.WGMemberExternal {
			return fmt.Errorf("wireguard %d is an external device and only speaks udp", w.ID)
		}
	}
	return nil
}

type wireGuardLinkPair struct {
	forward *models.WireGuardLink
	reverse *models.WireGuardLink
}

func normalizeConfiguredDialMode(mode pb.WireGuardLinkDialMode) (pb.WireGuardLinkDialMode, error) {
	switch mode {
	case pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_UNSPECIFIED,
		pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_AUTO:
		return pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_AUTO, nil
	case pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE,
		pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE:
		return mode, nil
	default:
		return 0, fmt.Errorf("invalid wireguard link dial mode %d", mode)
	}
}

func buildWireGuardLinkPair(link *pb.WireGuardLink, networkID uint, endpoint *models.Endpoint) (*wireGuardLinkPair, error) {
	mode, err := normalizeConfiguredDialMode(link.GetDialMode())
	if err != nil {
		return nil, err
	}
	forward := &models.WireGuardLink{}
	forward.FromPB(link)
	forward.NetworkID = networkID
	reverse := &models.WireGuardLink{}
	reverse.FromPB((&defs.WireGuardLink{WireGuardLink: link}).GetReverse().WireGuardLink)
	reverse.NetworkID = networkID

	switch mode {
	case pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE:
		forward.DialMode = pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE
		forward.ToEndpoint = endpoint
		forward.ToEndpointID = endpointID(endpoint)
		reverse.DialMode = pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE
	case pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE:
		forward.DialMode = pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE
		reverse.DialMode = pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE
	default:
		forward.DialMode = pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_AUTO
		reverse.DialMode = pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_AUTO
	}
	if forward.DialMode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE {
		forward.ToEndpoint = nil
		forward.ToEndpointID = nil
	}
	reverse.ToEndpoint = nil
	reverse.ToEndpointID = nil
	return &wireGuardLinkPair{forward: forward, reverse: reverse}, nil
}

func endpointID(endpoint *models.Endpoint) *uint {
	if endpoint == nil || endpoint.ID == 0 {
		return nil
	}
	id := endpoint.ID
	return &id
}

func loadConfiguredLinkEndpoint(q dao.Query, userInfo models.UserInfo, link *pb.WireGuardLink, from, to *models.WireGuard) (*models.Endpoint, error) {
	mode, err := normalizeConfiguredDialMode(link.GetDialMode())
	if err != nil {
		return nil, err
	}
	if mode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE || link.GetToEndpoint().GetId() == 0 {
		return nil, nil
	}
	endpoint, err := q.GetEndpointByID(userInfo, uint(link.GetToEndpoint().GetId()))
	if err != nil {
		return nil, err
	}
	if endpoint.WireGuardID == nil || *endpoint.WireGuardID != to.ID {
		return nil, fmt.Errorf("endpoint %d does not belong to target wireguard %d", endpoint.ID, to.ID)
	}
	if from.NetworkID == 0 || from.NetworkID != to.NetworkID {
		return nil, errors.New("wireguard not in same network")
	}
	if err := validateLinkTransport(from, to, endpoint); err != nil {
		return nil, err
	}
	return endpoint, nil
}
