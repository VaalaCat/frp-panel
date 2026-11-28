//go:build !windows
// +build !windows

package wg

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"

	"github.com/gin-gonic/gin"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/wg/multibind"
	"github.com/VaalaCat/frp-panel/services/wg/transport/ws"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

func incomingPeerTransport(adjs map[uint32]*pb.WireGuardLinks, peerID, localID uint32) string {
	for _, link := range adjs[peerID].GetLinks() {
		if link.GetToWireguardId() == localID {
			endpoint := link.GetToEndpoint()
			return transportNameOf(endpoint.GetType(), endpoint.GetUri())
		}
	}
	return ""
}

func (w *wireGuard) initTransports() error {
	log := w.svcLogger.WithField("op", "initTransports")

	wsTrans, err := ws.NewWSBind(w.ctx, ws.TransportIdentity{
		NetworkID:   w.ifce.GetNetworkId(),
		WireGuardID: w.ifce.GetId(),
		PrivateKey:  w.ifce.GetParsedPrivKey(),
	})
	if err != nil {
		return fmt.Errorf("create websocket transport: %w", err)
	}
	w.wsBind = wsTrans
	w.multiBind = multibind.NewMultiBind(
		w.svcLogger,
		multibind.NewTransport(conn.NewDefaultBind(), "udp"),
		multibind.NewTransport(wsTrans, "ws"),
	)

	engine := gin.New()
	engine.Any(defs.DefaultWSHandlerPath, newWSTransportGinHandler(wsTrans.HandleHTTP, func(err error) {
		w.svcLogger.WithError(err).Debug("websocket transport request ended")
	}))

	// if ws listen port not set, use wg listen port, share tcp and udp port
	listenPort := w.ifce.GetWsListenPort()
	if listenPort == 0 {
		listenPort = w.ifce.GetListenPort()
	}
	srv, err := startWSHTTPServer(fmt.Sprintf(":%d", listenPort), engine)
	if err != nil {
		return errors.Join(fmt.Errorf("listen ws transport on port %d", listenPort), err)
	}
	w.wsHTTPServer = srv

	log.Infof("WS transport engine running on port %d", listenPort)
	return nil
}

func buildWSTransPeerTargets(peers []*defs.WireGuardPeerConfig) ([]ws.PeerTarget, error) {
	targets := make([]ws.PeerTarget, 0, len(peers))
	for i, peer := range peers {
		if peer == nil || peer.WireGuardPeerConfig == nil {
			return nil, fmt.Errorf("websocket transport peer at index %d is nil", i)
		}
		publicKey, err := wgtypes.ParseKey(peer.GetPublicKey())
		if err != nil {
			return nil, fmt.Errorf("parse websocket transport peer %d public key: %w", peer.GetId(), err)
		}
		target := ws.PeerTarget{PeerID: peer.GetId(), PublicKey: publicKey}
		if endpoint := peer.GetEndpoint(); endpoint != nil && endpoint.GetType() == defs.TransportWS {
			target.DialURL, err = url.Parse(endpoint.GetUri())
			if err != nil {
				return nil, fmt.Errorf("parse websocket transport peer %d endpoint: %w", peer.GetId(), err)
			}
		}
		targets = append(targets, target)
	}
	if _, err := ws.BuildPeerTargetIndex(targets); err != nil {
		return nil, fmt.Errorf("validate websocket transport peers: %w", err)
	}
	return targets, nil
}

func (w *wireGuard) applyPeersWithWSTargets(peers []*defs.WireGuardPeerConfig, apply func() error) error {
	if w.wsBind == nil {
		return apply()
	}
	targets, err := buildWSTransPeerTargets(peers)
	if err != nil {
		return err
	}
	previous, err := w.wsBind.ReplacePeerTargets(targets)
	if err != nil {
		return err
	}
	if err := apply(); err != nil {
		w.wsBind.RestorePeerTargets(previous)
		return err
	}
	w.wsBind.CommitPeerTargets(previous)
	return nil
}

// startWSHTTPServer 同步在 addr 建立 TCP 监听：监听失败立即返回错误（不再像旧实现把
// engine.Run 的错误吞在后台 goroutine 里导致 Start 恒成功），随后后台 Serve。返回的
// *http.Server 交由 Stop/回滚 Close。
func startWSHTTPServer(addr string, handler http.Handler) (*http.Server, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	srv := &http.Server{Handler: handler}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			// 正常关闭返回 ErrServerClosed，不记为错误；其余异常退出仅可能发生在
			// Listen 成功之后，罕见，交由上层通过连接失败感知。
			_ = err
		}
	}()
	return srv, nil
}
