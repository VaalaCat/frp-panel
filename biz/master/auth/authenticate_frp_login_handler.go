package auth

import (
	"crypto/subtle"
	"net/http"

	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/cache"
	"github.com/VaalaCat/frp-panel/services/dao"
	plugin "github.com/fatedier/frp/pkg/plugin/server"
)

func HandleLogin(ctx *app.Context) (interface{}, error) {
	var r plugin.Request
	var content plugin.LoginContent
	r.Content = &content
	if err := ctx.GetGinCtx().BindJSON(&r); err != nil {
		return nil, &HTTPError{
			Code: http.StatusBadRequest,
			Err:  err,
		}
	}

	var res plugin.Response
	token := content.Metas["token"]
	if len(content.User) == 0 || len(token) == 0 {
		res.Reject = true
		res.RejectReason = "user or meta token can not be empty"
		return res, nil
	}

	cache.FRPAuthMu.RLock()
	defer cache.FRPAuthMu.RUnlock()
	var userToken []byte
	if cache.Get() != nil {
		userToken, _ = cache.Get().Get([]byte(content.User))
	}
	if len(userToken) == 0 {
		u, err := dao.NewQuery(ctx).GetUserByUserName(content.User)
		if err != nil || u == nil || !u.Valid() || u.GetToken() == "" {
			res.Reject = true
			res.RejectReason = "invalid frp auth"
			return res, nil
		}
		if cache.Get() != nil {
			cache.Get().Set([]byte(u.GetUserName()), []byte(u.GetToken()), 0)
		}
		userToken = []byte(u.GetToken())
	}

	if subtle.ConstantTimeCompare(userToken, []byte(token)) == 1 {
		res.Unchange = true
		return res, nil
	}

	res.Reject = true
	res.RejectReason = "invalid meta token"
	return res, nil
}
