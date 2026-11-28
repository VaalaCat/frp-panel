import type { Edge as XEdge, Node as XNode } from '@xyflow/react'
import type { WireGuardLink, WireGuardConfig, WGDeviceRuntimeInfo, WGPeerRuntimeInfo } from '@/lib/pb/types_wg'
import type { ClientStatus } from '@/lib/pb/api_master'
import { TerminalNode } from '@/components/canvas/types'

/**
 * WireGuard 节点数据
 */
export type WGNodeData = {
  label: string
  config?: WireGuardConfig
  runtime?: WGDeviceRuntimeInfo
  clientStatus?: ClientStatus
}

/**
 * WireGuard 边数据
 */
export type WGEdgeData = {
  link: WireGuardLink
  // 计算出的性能指标
  quality?: 'excellent' | 'good' | 'fair' | 'poor'
  // 是否为双向连接
  isBidirectional?: boolean
  // master 差分速率（bps），用于边宽度编码
  rateBps?: number
  // 是否在当前选路 plan 的 UsedEdges 中（false=备用边，渲染为虚线）
  inUse?: boolean
  // 当前生效传输层："udp" | "ws"
  activeTransport?: string
  // 本条边是否来自 SPF（spf=true）请求的响应：inUse/activeTransport/rateBps 这几个字段
  // 只有 master 在 SPF 模式（annotateTopologyEdges）下才会真正填充；全量拓扑模式
  // （spf=false，BuildGraph 的原始候选图）请求不会填充，此时 pb 的 bool/string/number
  // 零值会让每条边看起来都像"备用边 + UDP"。Edge.tsx 必须用这个字段而不是字段本身的
  // 真假来决定要不要据此渲染虚线/角标。
  annotated?: boolean
}

/**
 * WireGuard 节点类型
 */
export type WGNode = XNode<WGNodeData, 'wg'>

/**
 * WireGuard 边类型
 */
export type WGEdge = XEdge<WGEdgeData, 'wgEdge'>

/**
 * 拓扑节点（包括WG节点和终端节点）
 */
export type TopologyNode = WGNode | TerminalNode

/**
 * 拓扑数据
 */
export type TopologyData = {
  nodes: TopologyNode[]
  edges: WGEdge[]
}

/**
 * 节点统计信息
 */
export type NodeStats = {
  peerCount: number
  totalTx: number
  totalRx: number
  avgLatency?: number
  lastHandshake?: number
  isOnline: boolean
}

/**
 * 边统计信息
 */
export type EdgeStats = {
  latency: number
  upBandwidth: number
  downBandwidth: number
  isActive: boolean
  packetLoss?: number
}

/**
 * 回调函数类型
 */
export type OnEdgeClick = (edgeId: string) => void
export type OnNodeClick = (nodeId: string) => void
export type OnNodeDoubleClick = (nodeId: string) => void
