package dao

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestResourceUUIDTreatsMalformedIDAsNotFound(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	q := NewQuery(ctx)

	for _, resourceUUID := range []string{"nonexistent", uuid.Nil.String()} {
		_, err := q.GetWireGuardResourceIDByUUID(userInfo, "networks", resourceUUID)
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("UUID %q: want gorm.ErrRecordNotFound, got %v", resourceUUID, err)
		}
	}

	_, err := q.GetWireGuardResourceIDByUUID(userInfo, "users", uuid.NewString())
	if err == nil || errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("table outside the allowlist must stay an ordinary error, got %v", err)
	}
}
