package platform

import (
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/gin-gonic/gin"
)

// GetOverviewTraffic 读取日期参数并返回账户流量概览。
func GetOverviewTraffic(application app.Application) gin.HandlerFunc {
	return func(c *gin.Context) {
		// 1. 读取账户和日期范围，查询流量概览。
		ctx := app.NewContext(c, application)
		response, err := dao.NewQuery(ctx).GetOverviewTraffic(common.GetUserInfo(ctx), c.Query("startDay"), c.Query("endDay"))

		// 2. 返回标准状态和流量数据。
		if err != nil {
			common.ErrResp(c, &pb.CommonResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_INVALID, Message: err.Error()}}, err.Error())
			return
		}
		response.Status = &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}
		common.OKResp(c, response)
	}
}
