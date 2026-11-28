package frps

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	plugin "github.com/fatedier/frp/pkg/plugin/server"
	"google.golang.org/protobuf/proto"
)

// localAuth 随一个 FRPS Service 存活；认证只读取最后成功同步的快照。
type localAuth struct {
	snapshot atomic.Pointer[pb.FRPServerAuth]
	server   *http.Server
	done     chan struct{}
}

func newLocalAuth(snapshot *pb.FRPServerAuth) (*localAuth, error) {
	a := &localAuth{done: make(chan struct{})}
	if err := a.update(snapshot); err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	a.server = &http.Server{Addr: listener.Addr().String(), Handler: http.HandlerFunc(a.login), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		defer close(a.done)
		_ = a.server.Serve(listener)
	}()
	return a, nil
}

func (a *localAuth) update(snapshot *pb.FRPServerAuth) error {
	if snapshot == nil || (len(snapshot.TokenSha256) != 0 && (len(snapshot.TokenSha256) != sha256.Size || snapshot.User == "")) {
		return fmt.Errorf("invalid local frp authentication snapshot")
	}
	a.snapshot.Store(proto.Clone(snapshot).(*pb.FRPServerAuth))
	return nil
}

func (a *localAuth) plugin() v1.HTTPPluginOptions {
	return v1.HTTPPluginOptions{Name: defs.FRP_Plugin_Multiuser, Ops: []string{plugin.OpLogin}, Addr: a.server.Addr, Path: "/auth"}
}

func (a *localAuth) close() {
	_ = a.server.Close()
	<-a.done
}

func (a *localAuth) login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/auth" {
		http.NotFound(w, r)
		return
	}
	var content plugin.LoginContent
	request := plugin.Request{Content: &content}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&request); err != nil || request.Op != plugin.OpLogin {
		http.Error(w, "invalid login request", http.StatusBadRequest)
		return
	}
	snapshot := a.snapshot.Load()
	token := content.Metas[defs.FRPAuthTokenKey]
	digest := sha256.Sum256([]byte(token))
	result := plugin.Response{Reject: true, RejectReason: "invalid meta token"}
	if token != "" && content.User == snapshot.User && subtle.ConstantTimeCompare(digest[:], snapshot.TokenSha256) == 1 {
		result = plugin.Response{Unchange: true}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}
