package visitor

import (
	"encoding/json"

	"github.com/VaalaCat/frp-panel/models"
	"gorm.io/datatypes"
)

func decodeFRPClientVisitor(visitorID, clientID string, data []byte) (*models.FRPClientVisitor, error) {
	var config models.FRPClientVisitorConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, err
	}
	return &models.FRPClientVisitor{
		FRPClientVisitorID: visitorID,
		FRPClientID:        clientID,
		Name:               config.Name(),
		VisitorType:        config.Type(),
		TypedConfig:        datatypes.NewJSONType(config),
	}, nil
}
