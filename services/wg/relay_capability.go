package wg

// RelayCapability 描述本节点能否作为中继转发（spec §4.1）。
// 定义挪到无 tag 文件：wireguard_kernel.go（平台无关主体）与 embedded 的 wireGuard/wireguard_types.go
// 都要在所有平台（含 windows）可见此类型；sysctl_linux.go / sysctl_other.go 只保留检测函数。
type RelayCapability struct {
	IPv4Capable bool
	IPv6Capable bool
	Reason      string // IPv4 不可用原因；可用时为空
}
