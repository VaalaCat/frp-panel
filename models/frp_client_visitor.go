package models

import (
	"encoding/json"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"gorm.io/datatypes"
)

// FRPClientVisitor 描述 FRPClient 的一个 Visitor 配置。
type FRPClientVisitor struct {
	FRPClientVisitorID string                                     `gorm:"column:frp_client_visitor_id;type:varchar(36);primaryKey"`
	TenantID           int                                        `gorm:"not null;uniqueIndex:idx_frp_client_visitor_name"`
	FRPClientID        string                                     `gorm:"column:frp_client_id;type:varchar(36);not null;index;uniqueIndex:idx_frp_client_visitor_name"`
	Name               string                                     `gorm:"type:varchar(255);not null;uniqueIndex:idx_frp_client_visitor_name"`
	VisitorType        string                                     `gorm:"type:varchar(16);not null"`
	TypedConfig        datatypes.JSONType[FRPClientVisitorConfig] `gorm:"type:text;not null"`
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

func (*FRPClientVisitor) TableName() string { return "frp_client_visitors" }

func (v *FRPClientVisitor) ToPB() (*pb.FRPClientVisitorInfo, error) {
	typedConfigJSON, err := json.Marshal(v.TypedConfig.Data())
	if err != nil {
		return nil, err
	}
	return &pb.FRPClientVisitorInfo{
		FrpClientVisitorId: v.FRPClientVisitorID,
		FrpClientId:        v.FRPClientID,
		Name:               v.Name,
		VisitorType:        v.VisitorType,
		TypedConfigJson:    typedConfigJSON,
	}, nil
}
