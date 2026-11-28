package mux

import (
	"crypto/tls"
	"errors"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"google.golang.org/grpc"
)

type MuxServer interface {
	Run()
	Stop()
}

type muxImpl struct {
	srv        *http.Server
	grpcServer *grpc.Server
	lis        net.Listener
	tls        bool
}

func NewMux(grpcServer *grpc.Server, apiServer http.Handler, lis net.Listener, creds *tls.Config) MuxServer {
	tlsServer := grpcHandlerFunc(grpcServer, apiServer)
	tlsServer.TLSConfig = creds
	return &muxImpl{
		srv:        tlsServer,
		grpcServer: grpcServer,
		lis:        lis,
		tls:        creds != nil,
	}
}

func (m *muxImpl) Run() {
	if m.lis == nil {
		return
	}
	var err error
	if m.tls {
		err = m.srv.ServeTLS(m.lis, "", "")
	} else {
		err = m.srv.Serve(m.lis)
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
		log.Printf("mux server: %v", err)
	}
}

func (m *muxImpl) Stop() {
	_ = m.srv.Close()
	m.grpcServer.Stop()
	if m.lis != nil {
		_ = m.lis.Close()
	}
}

func grpcHandlerFunc(grpcServer http.Handler, httpHandler http.Handler) *http.Server {
	protocols := &http.Protocols{}
	protocols.SetHTTP1(true)
	protocols.SetHTTP2(true)
	protocols.SetUnencryptedHTTP2(true)
	return &http.Server{Protocols: protocols, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor == 2 && strings.Contains(r.Header.Get("Content-Type"), "application/grpc") {
			grpcServer.ServeHTTP(w, r)
		} else {
			httpHandler.ServeHTTP(w, r)
		}
	}), ReadHeaderTimeout: time.Second * 30}
}
