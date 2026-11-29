package platform

import (
	"net"
	"strconv"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/gin-gonic/gin"
)

func GetPlatformInfo(appInstance app.Application) func(*gin.Context) {
	return func(c *gin.Context) {
		resp, err := getPlatformInfo(appInstance, c)
		if err != nil {
			common.ErrResp(c, &pb.CommonResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_INVALID, Message: err.Error()}}, err.Error())
			return
		}
		common.OKResp(c, resp)
	}
}

func getPlatformInfo(appInstance app.Application, c *gin.Context) (*pb.GetPlatformInfoResponse, error) {
	appCtx := app.NewContext(c, appInstance)
	userInfo := common.GetUserInfo(c)
	if !userInfo.Valid() {
		return &pb.GetPlatformInfoResponse{
			Status: &pb.Status{Code: pb.RespCode_RESP_CODE_INVALID, Message: "invalid user"},
		}, nil
	}
	response, err := dao.NewQuery(appCtx).GetPlatformResourceCounts(userInfo)
	if err != nil {
		return nil, err
	}
	cfg := appInstance.GetConfig()
	response.Status = &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}
	response.MasterRpcHost = cfg.Master.RPCHost
	response.MasterRpcPort = int32(cfg.Master.RPCPort)
	response.MasterApiPort = int32(cfg.Master.APIPort)
	response.MasterApiScheme = cfg.Master.APIScheme
	response.GithubProxyUrl = cfg.App.GithubProxyUrl
	response.AgentRpcUrl, response.AgentApiUrl = cfg.Agent.RPCURL, cfg.Agent.APIURL
	response.AgentReleaseTag = appInstance.GetRuntimeConfig().AgentReleaseTag
	if response.AgentReleaseTag == "" {
		response.AgentReleaseTag = conf.GetReleaseTag()
	}
	if response.AgentRpcUrl == "" {
		response.AgentRpcUrl = "grpc://" + net.JoinHostPort(cfg.Master.RPCHost, strconv.Itoa(cfg.Master.RPCPort))
	}
	if response.AgentApiUrl == "" {
		response.AgentApiUrl = cfg.Master.APIScheme + "://" + net.JoinHostPort(cfg.Master.APIHost, strconv.Itoa(cfg.Master.APIPort))
	}
	return response, nil
}
