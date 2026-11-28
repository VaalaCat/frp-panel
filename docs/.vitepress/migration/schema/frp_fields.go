// 从实际 FRP 类型生成可无损存储的字段结构，供浏览器阻止静默丢字段。
package main

import (
	"encoding/json"
	"github.com/fatedier/frp/pkg/config/types"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"reflect"
	"strings"
)

func shape(t reflect.Type, depth int) any {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == reflect.TypeOf(types.BandwidthQuantity{}) {
		return "bandwidth"
	}
	if depth > 20 {
		return nil
	}
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "integer"
	case reflect.Float32, reflect.Float64:
		return "number"
	case reflect.Map:
		return map[string]any{"$map": shape(t.Elem(), depth+1)}
	case reflect.Slice, reflect.Array:
		return []any{shape(t.Elem(), depth+1)}
	case reflect.Struct:
		out := map[string]any{}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if f.PkgPath != "" {
				continue
			}
			tag := strings.Split(f.Tag.Get("json"), ",")[0]
			if tag == "-" {
				continue
			}
			if f.Anonymous && tag == "" {
				if sub, ok := shape(f.Type, depth+1).(map[string]any); ok {
					for k, v := range sub {
						out[k] = v
					}
				}
				continue
			}
			if tag == "" {
				tag = f.Name
			}
			out[tag] = shape(f.Type, depth+1)
		}
		if len(out) == 0 {
			return nil
		}
		return out
	default:
		return nil
	}
}
func configFieldShapes() map[string]any {
	out := map[string]any{"common": shape(reflect.TypeOf(v1.ClientCommonConfig{}), 0), "server": shape(reflect.TypeOf(v1.ServerConfig{}), 0)}
	p := map[string]any{}
	for _, k := range []string{"tcp", "udp", "http", "https", "tcpmux", "stcp", "sudp", "xtcp"} {
		p[k] = shape(reflect.TypeOf(v1.NewProxyConfigurerByType(v1.ProxyType(k))), 0)
	}
	v := map[string]any{}
	for _, k := range []string{"stcp", "sudp", "xtcp"} {
		v[k] = shape(reflect.TypeOf(v1.NewVisitorConfigurerByType(v1.VisitorType(k))), 0)
	}
	out["proxy"] = p
	out["visitor"] = v
	plugins := map[string]any{}
	for _, kind := range []string{v1.PluginHTTP2HTTPS, v1.PluginHTTPProxy, v1.PluginHTTPS2HTTP, v1.PluginHTTPS2HTTPS, v1.PluginHTTP2HTTP, v1.PluginSocks5, v1.PluginStaticFile, v1.PluginUnixDomainSocket, v1.PluginTLS2Raw, v1.PluginVirtualNet} {
		raw, _ := json.Marshal(map[string]string{"type": kind})
		var plugin v1.TypedClientPluginOptions
		err := json.Unmarshal(raw, &plugin)
		if err != nil {
			panic(err)
		}
		plugins[kind] = shape(reflect.TypeOf(plugin.ClientPluginOptions), 0)
	}
	out["plugin"] = plugins
	out["visitorPlugin"] = map[string]any{v1.VisitorPluginVirtualNet: shape(reflect.TypeOf(v1.VirtualNetVisitorPluginOptions{}), 0)}
	return out
}
