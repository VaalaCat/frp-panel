package models

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
)

type GormArray[T any] []T

func (p GormArray[T]) Value() (driver.Value, error) {
	return json.Marshal(p)
}

func (p *GormArray[T]) Scan(data interface{}) error {
	raw, err := scanBytes(data)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, p)
}

type JSON[T any] struct {
	Data T
}

func (j JSON[T]) Value() (driver.Value, error) {
	return json.Marshal(j)
}

func (j *JSON[T]) Scan(value interface{}) error {
	raw, err := scanBytes(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, j)
}

func scanBytes(value interface{}) ([]byte, error) {
	switch v := value.(type) {
	case []byte:
		return v, nil
	case string:
		return []byte(v), nil
	default:
		return nil, fmt.Errorf("unsupported JSON scan type %T", value)
	}
}
