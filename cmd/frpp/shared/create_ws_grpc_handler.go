package shared

import (
	"bufio"
	"net"
	"strings"

	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/wsgrpc"
	"github.com/gin-gonic/gin"
)

// NewWSGrpcHandler 读取当前来源 IP 设置并升级 Agent 控制连接。
func NewWSGrpcHandler(instance app.Application, ws *wsgrpc.WSListener) gin.HandlerFunc {
	upgrade := wsgrpc.GinWSHandler(ws, nil)
	return func(c *gin.Context) {
		// 1. 按配置优先级从握手请求头取第一个有效 IP。
		cfg := instance.GetRuntimeConfig()
		ip := forwardedClientIP(c, cfg.ClientIPHeaders)

		// 2. 将新地址传给即将升级的连接。
		if ip != nil {
			host, _, err := net.SplitHostPort(c.Request.RemoteAddr)
			if socketIP := net.ParseIP(host); err == nil && socketIP != nil && !ip.Equal(socketIP) {
				writer := c.Writer
				c.Writer = &wsPeerWriter{ResponseWriter: writer, addr: &net.IPAddr{IP: ip}}
				defer func() { c.Writer = writer }()
			}
		}
		upgrade(c)
	}
}

// forwardedClientIP 按配置和请求头内的地址顺序返回第一个有效 IP。
func forwardedClientIP(c *gin.Context, headers []string) net.IP {
	// 1. 按配置顺序检查每个请求头的所有行及行内地址。
	for _, header := range headers {
		for _, line := range c.Request.Header.Values(header) {
			for value := range strings.SplitSeq(line, ",") {
				addr := strings.TrimSpace(value)
				if host, _, err := net.SplitHostPort(addr); err == nil {
					addr = host
				}
				if ip := net.ParseIP(addr); ip != nil {
					return ip
				}
			}
		}
	}
	return nil
}

type wsPeerWriter struct {
	gin.ResponseWriter
	addr net.Addr
}

// Hijack 接管连接并附上解析出的对端地址。
func (w *wsPeerWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	// 1. 保留升级所需的缓冲区，仅替换连接地址。
	conn, brw, err := w.ResponseWriter.Hijack()
	if err != nil {
		return conn, brw, err
	}
	return &wsPeerConn{Conn: conn, addr: w.addr}, brw, nil
}

type wsPeerConn struct {
	net.Conn
	addr net.Addr
}

// RemoteAddr 返回 WebSocket 握手解析出的来源地址。
func (c *wsPeerConn) RemoteAddr() net.Addr {
	// 1. 让 gRPC 从当前连接读取替换后的地址。
	return c.addr
}
