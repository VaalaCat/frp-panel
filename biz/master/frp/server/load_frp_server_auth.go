package server

import (
	"crypto/sha256"
	"errors"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
)

// loadFRPServerAuth 只同步 Server 所属账户的认证摘要；空快照使本地认证拒绝全部登录。
func loadFRPServerAuth(ctx *app.Context, ownerID, tenantID int) (*pb.FRPServerAuth, error) {
	owner, err := dao.NewQuery(ctx).GetUserByUserID(ownerID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &pb.FRPServerAuth{}, nil
	}
	if err != nil {
		return nil, status.Error(codes.Internal, "cannot load frp authentication")
	}
	if !owner.Valid() || owner.TenantID != tenantID || owner.UserName == "" || owner.Token == "" {
		return &pb.FRPServerAuth{}, nil
	}
	digest := sha256.Sum256([]byte(owner.Token))
	return &pb.FRPServerAuth{User: owner.UserName, TokenSha256: digest[:]}, nil
}
