package models

import (
	"fmt"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (w *WireGuard) BeforeCreate(*gorm.DB) error {
	if w.WireGuardEntity == nil {
		return fmt.Errorf("invalid wireguard entity")
	}
	w.UUID = uuid.NewString()
	return nil
}

func (n *Network) BeforeCreate(*gorm.DB) error {
	if n.NetworkEntity == nil {
		return fmt.Errorf("invalid network entity")
	}
	n.UUID = uuid.NewString()
	return nil
}

func (e *Endpoint) BeforeCreate(*gorm.DB) error {
	if e.EndpointEntity == nil {
		return fmt.Errorf("invalid endpoint entity")
	}
	e.UUID = uuid.NewString()
	return nil
}

func (l *WireGuardLink) BeforeCreate(*gorm.DB) error {
	if l.WireGuardLinkEntity == nil {
		return fmt.Errorf("invalid wireguard link entity")
	}
	l.UUID = uuid.NewString()
	return nil
}
