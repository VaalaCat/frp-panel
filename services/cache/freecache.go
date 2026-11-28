package cache

import (
	"context"
	"sync"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/coocood/freecache"
)

var (
	cache *freecache.Cache
	// FRPAuthMu 防止 token 更新失效缓存后，并发认证重新填入旧值。
	// ponytail: 用户更新全局串行；更新争用明显时再改为按用户名锁定。
	FRPAuthMu sync.RWMutex
)

func InitCache(cfg conf.Config) {
	FRPAuthMu.Lock()
	defer FRPAuthMu.Unlock()
	c := context.Background()
	cacheSize := cfg.Master.CacheSize * 1024 * 1024 // MB
	cache = freecache.NewCache(cacheSize)
	logger.Logger(c).Infof("init cache success, size: %d MB", cacheSize/1024/1024)
}

func Get() *freecache.Cache {
	return cache
}
