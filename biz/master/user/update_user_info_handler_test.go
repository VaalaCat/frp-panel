package user

import (
	"context"
	"testing"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/cache"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
)

// newAlice 为每个用例建立独立的内存库，种子用户 alice 的密码是 old-pass。
func newAlice(t *testing.T) (*app.Context, func(*pb.User, string) error, func(string) bool) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&models.User{}))
	manager := models.NewDBManager(defs.DBTypeSQLite3)
	manager.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, db)
	instance := app.NewApp()
	instance.SetDBManager(manager)
	cache.InitCache(conf.Config{})
	base := app.NewContext(context.Background(), instance)
	hashed, err := bcrypt.GenerateFromPassword([]byte("old-pass"), bcrypt.MinCost)
	require.NoError(t, err)
	require.NoError(t, dao.NewMutation(base).CreateUser(&models.UserEntity{
		UserID: 1, TenantID: 1, UserName: "alice", Email: "alice@example.com", Password: string(hashed),
	}))
	// handler 会原地修改上下文里的用户对象，每次调用都重新读取一份。
	update := func(info *pb.User, currentPassword string) error {
		user, err := dao.NewQuery(base).GetUserByUserID(1)
		require.NoError(t, err)
		ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, user), instance)
		req := &pb.UpdateUserInfoRequest{UserInfo: info}
		if currentPassword != "" {
			req.CurrentPassword = proto.String(currentPassword)
		}
		_, err = UpdateUserInfoHander(ctx, req)
		return err
	}
	passwordMatches := func(password string) bool {
		ok, _, err := dao.NewQuery(base).CheckUserPassword("alice", password)
		require.NoError(t, err)
		return ok
	}
	return base, update, passwordMatches
}

func TestUpdateUserInfo(t *testing.T) {
	t.Run("correct current password changes the password", func(t *testing.T) {
		_, update, passwordMatches := newAlice(t)
		require.NoError(t, update(&pb.User{RawPassword: proto.String("new-pass")}, "old-pass"))
		require.True(t, passwordMatches("new-pass"))
		require.False(t, passwordMatches("old-pass"))
	})

	t.Run("wrong current password is rejected", func(t *testing.T) {
		_, update, passwordMatches := newAlice(t)
		err := update(&pb.User{RawPassword: proto.String("new-pass")}, "bad")
		require.EqualError(t, err, "current password is incorrect")
		require.True(t, passwordMatches("old-pass"))
		require.False(t, passwordMatches("new-pass"))
	})

	t.Run("missing current password is rejected", func(t *testing.T) {
		_, update, passwordMatches := newAlice(t)
		err := update(&pb.User{RawPassword: proto.String("new-pass")}, "")
		require.EqualError(t, err, "current password is incorrect")
		require.True(t, passwordMatches("old-pass"))
	})

	t.Run("email change needs no current password", func(t *testing.T) {
		base, update, passwordMatches := newAlice(t)
		require.NoError(t, update(&pb.User{Email: proto.String("alice@new.example.com")}, ""))
		user, err := dao.NewQuery(base).GetUserByUserID(1)
		require.NoError(t, err)
		require.Equal(t, "alice@new.example.com", user.Email)
		require.True(t, passwordMatches("old-pass"))
	})
}
