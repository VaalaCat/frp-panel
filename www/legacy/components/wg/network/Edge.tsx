'use client'

import React from 'react'
import type { EdgeProps } from '@xyflow/react'
import { BaseEdge, getStraightPath, useNodes } from '@xyflow/react'
import type { WGEdge, WGNode } from './types'
import { NODE_WIDTH, NODE_HEIGHT } from './layout'

/**
 * 计算矩形和点的交点
 */
function getRectIntersection(
  rectX: number,
  rectY: number,
  rectWidth: number,
  rectHeight: number,
  pointX: number,
  pointY: number,
  dirX: number,
  dirY: number
): { x: number; y: number } {
  const centerX = rectX + rectWidth / 2
  const centerY = rectY + rectHeight / 2

  // 计算从矩形中心到目标点的方向
  const dx = dirX
  const dy = dirY
  const length = Math.sqrt(dx * dx + dy * dy)

  if (length === 0) return { x: centerX, y: centerY }

  const normalizedDx = dx / length
  const normalizedDy = dy / length

  // 计算与矩形边界的交点
  const halfWidth = rectWidth / 2
  const halfHeight = rectHeight / 2

  let t = Infinity
  let intersection = { x: centerX, y: centerY }

  // 检查与左右边的交点
  if (normalizedDx !== 0) {
    const tLeft = -halfWidth / normalizedDx
    const tRight = halfWidth / normalizedDx
    for (const tSide of [tLeft, tRight]) {
      if (tSide > 0 && tSide < t) {
        const y = normalizedDy * tSide
        if (Math.abs(y) <= halfHeight) {
          t = tSide
          intersection = { x: centerX + normalizedDx * tSide, y: centerY + normalizedDy * tSide }
        }
      }
    }
  }

  // 检查与上下边的交点
  if (normalizedDy !== 0) {
    const tTop = -halfHeight / normalizedDy
    const tBottom = halfHeight / normalizedDy
    for (const tSide of [tTop, tBottom]) {
      if (tSide > 0 && tSide < t) {
        const x = normalizedDx * tSide
        if (Math.abs(x) <= halfWidth) {
          t = tSide
          intersection = { x: centerX + normalizedDx * tSide, y: centerY + normalizedDy * tSide }
        }
      }
    }
  }

  return intersection
}

const WGEdgeComponent: React.FC<EdgeProps<WGEdge>> = (props) => {
  const { id, source, target, selected, data, label } = props
  const nodes = useNodes<WGNode>()

  const sourceNode = nodes.find((n) => n.id === source)
  const targetNode = nodes.find((n) => n.id === target)

  if (!sourceNode || !targetNode) {
    return null
  }

  // 获取节点尺寸
  const sourceWidth = sourceNode.width ?? NODE_WIDTH
  const sourceHeight = sourceNode.height ?? NODE_HEIGHT
  const targetWidth = targetNode.width ?? NODE_WIDTH
  const targetHeight = targetNode.height ?? NODE_HEIGHT

  // 计算节点中心点
  const sourceCenterX = sourceNode.position.x + sourceWidth / 2
  const sourceCenterY = sourceNode.position.y + sourceHeight / 2
  const targetCenterX = targetNode.position.x + targetWidth / 2
  const targetCenterY = targetNode.position.y + targetHeight / 2

  // 计算方向向量
  let dirX = targetCenterX - sourceCenterX
  let dirY = targetCenterY - sourceCenterY

  // 如果是双向边（通过 data.isBidirectional 判断），给每条边都添加一个垂直偏移
  // 总是向右偏移（相对于边的方向），这样方向相反的两条边会向相反方向偏移，形成平行的双向通道
  const isBidirectional = data?.isBidirectional && source !== target

  if (isBidirectional) {
    const OFFSET = 22 // 偏移像素，增加以避免重叠
    const length = Math.sqrt(dirX * dirX + dirY * dirY)

    if (length > 0) {
      const perpX = -dirY / length * OFFSET
      const perpY = dirX / length * OFFSET

      // 偏移中心点
      const offsetSourceX = sourceCenterX + perpX
      const offsetSourceY = sourceCenterY + perpY
      const offsetTargetX = targetCenterX + perpX
      const offsetTargetY = targetCenterY + perpY

      // 重新计算方向
      dirX = offsetTargetX - offsetSourceX
      dirY = offsetTargetY - offsetSourceY

      // 使用偏移后的中心点计算交点
      const sourceIntersection = getRectIntersection(
        sourceNode.position.x,
        sourceNode.position.y,
        sourceWidth,
        sourceHeight,
        offsetTargetX,
        offsetTargetY,
        dirX,
        dirY
      )

      const targetIntersection = getRectIntersection(
        targetNode.position.x,
        targetNode.position.y,
        targetWidth,
        targetHeight,
        offsetSourceX,
        offsetSourceY,
        -dirX,
        -dirY
      )

      // 再次偏移交点
      const sourceOffsetIntersection = {
        x: sourceIntersection.x + perpX,
        y: sourceIntersection.y + perpY
      }
      const targetOffsetIntersection = {
        x: targetIntersection.x + perpX,
        y: targetIntersection.y + perpY
      }

      const [edgePath] = getStraightPath({
        sourceX: sourceOffsetIntersection.x,
        sourceY: sourceOffsetIntersection.y,
        targetX: targetOffsetIntersection.x,
        targetY: targetOffsetIntersection.y,
      })

      return renderEdge(edgePath, sourceOffsetIntersection, targetOffsetIntersection, dirX, dirY)
    }
  }

  // 计算边的起点和终点（在矩形边界上）
  const sourceIntersection = getRectIntersection(
    sourceNode.position.x,
    sourceNode.position.y,
    sourceWidth,
    sourceHeight,
    targetCenterX,
    targetCenterY,
    dirX,
    dirY
  )

  const targetIntersection = getRectIntersection(
    targetNode.position.x,
    targetNode.position.y,
    targetWidth,
    targetHeight,
    sourceCenterX,
    sourceCenterY,
    -dirX,
    -dirY
  )

  const [edgePath] = getStraightPath({
    sourceX: sourceIntersection.x,
    sourceY: sourceIntersection.y,
    targetX: targetIntersection.x,
    targetY: targetIntersection.y,
  })

  return renderEdge(edgePath, sourceIntersection, targetIntersection, dirX, dirY)

  function renderEdge(
    path: string,
    sourcePos: { x: number; y: number },
    targetPos: { x: number; y: number },
    dx: number,
    dy: number
  ) {
    // 边的样式配置
    const isActive = data?.link?.active ?? false
    // annotated：本条边是否来自 SPF 模式的响应。全量拓扑（非 SPF）请求里 master 不会走
    // annotateTopologyEdges，inUse/activeTransport/rateBps 全是 pb 零值（false/''/0），
    // 不能据此渲染"备用边"虚线或"UDP"角标/速率宽度——否则全量拓扑里每条边都会被误判
    // 成备用 UDP 边（Fix D）。
    const annotated = data?.annotated ?? false
    const inUse = data?.inUse ?? data?.link?.inUse ?? false
    const rateBps = data?.rateBps ?? data?.link?.rateBps ?? 0
    const activeTransport = data?.activeTransport ?? data?.link?.activeTransport ?? ''
    const latencyMs = data?.link?.latencyMs ?? 999

    // 按延迟分档着色：<50ms 绿，<150ms 黄，否则红（latencyMs 在两种模式下都有效，不受 annotated 影响）
    const latencyColor = latencyMs < 50 ? '#22c55e' : latencyMs < 150 ? '#eab308' : '#ef4444'

    const strokeColor = selected
      ? '#6366f1'
      : isActive
        ? latencyColor
        : '#cbd5e1'

    // 速率对数缩放宽度只在 annotated 时使用真实 rateBps；非 annotated（全量拓扑）回退到
    // 修复前的固定宽度，避免全量图里的 rateBps 零值把所有激活边都画成最细的线。
    const strokeWidth = selected
      ? 3
      : isActive
        ? (annotated ? Math.min(1 + Math.log10(1 + rateBps / 1000), 5) : 2.5)
        : 1.5

    // 备用边（不在当前选路 plan 的 UsedEdges 中）渲染为虚线——只在 annotated 时生效
    const isBackupEdge = annotated && isActive && !inUse

    // 传输层角标——只在 annotated 时展示，避免全量拓扑里把每条边都标成 UDP
    const transportBadge = activeTransport === 'ws' ? 'WS' : 'UDP'

    // 计算标签位置
    const labelX = (sourcePos.x + targetPos.x) / 2
    const labelY = (sourcePos.y + targetPos.y) / 2

    // 计算标签角度
    const angle = Math.atan2(dy, dx) * (180 / Math.PI)
    const labelAngle = angle > 90 || angle < -90 ? angle + 180 : angle

    // 构建显示标签 - 简化格式，激活边追加传输层角标
    const baseLabel = String(label || (data?.link
      ? `${data.link.latencyMs}ms ${data.link.upBandwidthMbps}↑ ${data.link.downBandwidthMbps}↓`
      : ''))
    const displayLabel = annotated && isActive && baseLabel ? `${baseLabel} · ${transportBadge}` : baseLabel

    const routes = data?.link?.routes || []
    const hasRoutes = routes.length > 0
    const routesLabel = hasRoutes
      ? (routes.length > 1 || routes[0].length > 15
        ? `${routes.length} Routes`
        : routes[0])
      : ''

    // 计算标签尺寸
    const displayLabelWidth = displayLabel.length * 5.6 + 16
    const routesLabelWidth = routesLabel.length * 4.5 + 16
    const rectWidth = Math.max(displayLabelWidth, hasRoutes ? routesLabelWidth : 0)
    const rectHeight = hasRoutes ? 28 : 18
    const rectY = hasRoutes ? -14 : -9

    return (
      <>
        <BaseEdge
          id={id}
          path={path}
          style={{
            stroke: strokeColor,
            strokeWidth,
            strokeDasharray: !isActive || isBackupEdge ? '6 4' : undefined,
            strokeLinecap: 'round',
          }}
        />

        {(displayLabel || hasRoutes) && (
          <g transform={`translate(${labelX}, ${labelY})`}>
            <g transform={`rotate(${labelAngle})`}>
              {/* 标签背景 */}
              <rect
                x={-rectWidth / 2}
                y={rectY}
                width={rectWidth}
                height={rectHeight}
                rx={3}
                fill="white"
                fillOpacity={0.95}
                stroke={strokeColor}
                strokeWidth={1}
                className="pointer-events-none"
              />
              {/* 标签文本 */}
              <text
                className="text-[10px] font-mono pointer-events-none select-none"
                textAnchor="middle"
                dominantBaseline="middle"
                y={hasRoutes ? -4 : 0}
                fill={strokeColor}
              >
                {displayLabel}
              </text>
              {hasRoutes && (
                <text
                  className="text-[8px] font-mono pointer-events-none select-none"
                  textAnchor="middle"
                  dominantBaseline="middle"
                  y={6}
                  fill={strokeColor}
                  opacity={0.8}
                >
                  {routesLabel}
                </text>
              )}
            </g>
          </g>
        )}
      </>
    )
  }
}

export default WGEdgeComponent
