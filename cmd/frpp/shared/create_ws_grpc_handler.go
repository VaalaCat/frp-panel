package shared

import (
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/wsgrpc"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func NewWSGrpcHandler(ctx *app.Context, ws *wsgrpc.WSListener, upgrader *websocket.Upgrader) gin.HandlerFunc {
	return wsgrpc.GinWSHandler(ws, upgrader)
}
