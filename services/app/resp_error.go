package app

import "github.com/VaalaCat/frp-panel/pb"

// RespError 是带响应码的哨兵错误：dao 用它声明业务错误，Wrapper 据此填写 Status.Code。
type RespError struct {
	Code    pb.RespCode
	Message string
}

func (e *RespError) Error() string { return e.Message }
