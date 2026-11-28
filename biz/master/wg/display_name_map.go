package wg

import (
	"encoding/hex"
	"errors"
	"fmt"
	"sort"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

type wireGuardDisplayNames struct {
	ByID        map[uint32]string
	ByPublicKey map[string]string
}

func buildWireGuardDisplayNames(members []*models.WireGuard) (wireGuardDisplayNames, error) {
	validMembers := make([]*models.WireGuard, 0, len(members))
	for _, member := range members {
		if member != nil && member.ID != 0 {
			validMembers = append(validMembers, member)
		}
	}
	sort.SliceStable(validMembers, func(i, j int) bool { return validMembers[i].ID < validMembers[j].ID })

	names := wireGuardDisplayNames{
		ByID:        make(map[uint32]string, len(validMembers)),
		ByPublicKey: make(map[string]string, len(validMembers)),
	}
	type publicKeyMember struct {
		id          uint32
		displayName string
	}
	publicKeyMembers := make(map[string][]publicKeyMember, len(validMembers))
	var buildErrors []error
	for _, member := range validMembers {
		id := uint32(member.ID)
		names.ByID[id] = member.DisplayName
		publicKey, err := member.DerivePublicKey()
		if err != nil {
			buildErrors = append(buildErrors, fmt.Errorf("derive public key for wireguard %d: %w", id, err))
			continue
		}
		publicKeyMembers[publicKey] = append(publicKeyMembers[publicKey], publicKeyMember{id: id, displayName: member.DisplayName})
	}

	publicKeys := make([]string, 0, len(publicKeyMembers))
	for publicKey := range publicKeyMembers {
		publicKeys = append(publicKeys, publicKey)
	}
	sort.Strings(publicKeys)
	for _, publicKey := range publicKeys {
		owners := publicKeyMembers[publicKey]
		if len(owners) == 1 {
			names.ByPublicKey[publicKey] = owners[0].displayName
			continue
		}
		ownerIDs := make([]uint32, 0, len(owners))
		for _, owner := range owners {
			ownerIDs = append(ownerIDs, owner.id)
		}
		buildErrors = append(buildErrors, fmt.Errorf("duplicate public key for wireguards %v", ownerIDs))
	}
	return names, errors.Join(buildErrors...)
}

func fillRuntimeDisplayNames(info *pb.WGDeviceRuntimeInfo, selfID uint32, names wireGuardDisplayNames) {
	if info == nil {
		return
	}
	info.DisplayName = names.ByID[selfID]
	for _, peer := range info.Peers {
		if peer == nil {
			continue
		}
		peer.DisplayName = ""
		if displayName, ok := names.ByPublicKey[peer.PublicKey]; ok {
			peer.DisplayName = displayName
			continue
		}
		if keyBytes, err := hex.DecodeString(peer.PublicKey); err == nil && len(keyBytes) == wgtypes.KeyLen {
			var key wgtypes.Key
			copy(key[:], keyBytes)
			peer.DisplayName = names.ByPublicKey[key.String()]
		}
	}
}
