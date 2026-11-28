'use client'

import React, { useCallback, useMemo } from 'react'
import type { NodeProps } from '@xyflow/react'
import { Handle, Position, useConnection } from '@xyflow/react'
import { useQuery } from '@tanstack/react-query'
import {
  Activity,
  Clock,
  FileText,
  Network,
  Server,
  Terminal,
  TrendingDown,
  TrendingUp,
  Wifi,
  WifiOff,
} from 'lucide-react'
import { useRouter } from 'next/router'
import { useTranslation } from 'react-i18next'
import { getClientsStatus } from '@/api/platform'
import { getWireGuardRuntime } from '@/api/wg'
import { Badge } from '@/components/ui/badge'
import { ContextMenu, ContextMenuContent, ContextMenuItem, ContextMenuTrigger } from '@/components/ui/context-menu'
import { ClientStatus_Status } from '@/lib/pb/api_master'
import { GetWireGuardRuntimeInfoRequest } from '@/lib/pb/api_wg'
import { ClientType } from '@/lib/pb/common'
import { cn, formatBytes } from '@/lib/utils'
import { wireGuardLabel, wireGuardSecondaryText } from '@/lib/wg-display'
import type { WGNode } from './types'

interface NodeComponentProps extends NodeProps<WGNode> {
  onOpenTerminal?: (clientId: string, clientType: number) => void
  onOpenLog?: (clientId: string, clientType: number) => void
}

const WGNodeComponent: React.FC<NodeComponentProps> = ({
  id,
  data,
  selected,
  onOpenTerminal,
  onOpenLog,
}) => {
  const connection = useConnection()
  const router = useRouter()
  const { t } = useTranslation()
  const clientId = data.config?.clientId
  const isTarget = !!connection.inProgress && connection.fromNode?.id !== id

  const { data: clientStatusData } = useQuery({
    queryKey: ['clientStatus', clientId],
    queryFn: async () => {
      if (!clientId) return undefined
      return getClientsStatus({ clientIds: [clientId], clientType: ClientType.FRPC })
    },
    enabled: !!clientId,
    refetchInterval: 15000,
  })

  const { data: runtimeData } = useQuery({
    queryKey: ['wgRuntime', id],
    queryFn: () => getWireGuardRuntime(GetWireGuardRuntimeInfoRequest.create({ id: Number(id) })),
    enabled: !!id && !Number.isNaN(Number(id)),
    refetchInterval: 15000,
  })

  const stats = useMemo(() => {
    const runtime = runtimeData?.wgDeviceRuntimeInfo
    const clientStatus = clientStatusData?.clients[clientId || '']
    const peers = runtime?.peers ?? []
    const lastHandshake = peers
      .map((peer) => Number(peer.lastHandshakeTimeSec || 0))
      .filter((timestamp) => timestamp > 0)
      .sort((left, right) => right - left)[0]

    return {
      runtime,
      isOnline: clientStatus?.status === ClientStatus_Status.ONLINE,
      ping: clientStatus?.ping,
      peerCount: peers.length,
      totalTx: peers.reduce((total, peer) => total + (Number(peer.txBytes) || 0), 0),
      totalRx: peers.reduce((total, peer) => total + (Number(peer.rxBytes) || 0), 0),
      lastHandshake,
    }
  }, [runtimeData, clientStatusData, clientId])

  const endpoint = useCallback(() => {
    const advertisedEndpoint = data.config?.advertisedEndpoints?.[0]
    if (!advertisedEndpoint) return '-'
    if (advertisedEndpoint.uri) return advertisedEndpoint.uri
    if (advertisedEndpoint.host && advertisedEndpoint.port) {
      return `${advertisedEndpoint.host}:${advertisedEndpoint.port}`
    }
    return '-'
  }, [data.config?.advertisedEndpoints])

  const displayName = wireGuardLabel(data.config ?? {}, t('wg.display.unnamedMember'))
  const secondary = wireGuardSecondaryText(data.config ?? {}) || '-'
  const kind = data.config?.memberKind === 'external' ? 'external' : 'managed'
  const kindLabel = kind === 'external' ? t('wg.members.kindExternal') : t('wg.members.kindManaged')
  const statusLabel = kind === 'external'
    ? t('wg.members.statusNoData')
    : stats.isOnline
      ? t('wg.members.statusOnline')
      : t('wg.members.statusOffline')
  const statusText = stats.ping !== undefined && stats.isOnline ? `${statusLabel} · ${stats.ping}ms` : statusLabel
  const virtualAddress = stats.runtime
    ? `${stats.runtime.virtualIp || '-'}${stats.runtime.listenPort ? `:${stats.runtime.listenPort}` : ''}`
    : '-'
  const tagText = data.config?.tags?.join(', ') ?? ''

  const openTerminal = (event: React.MouseEvent) => {
    event.stopPropagation()
    event.preventDefault()
    if (clientId) onOpenTerminal?.(clientId, ClientType.FRPC)
  }

  const openLog = (event: React.MouseEvent) => {
    event.stopPropagation()
    event.preventDefault()
    if (clientId) onOpenLog?.(clientId, ClientType.FRPC)
  }

  return (
    <ContextMenu>
      <ContextMenuTrigger asChild>
        <div
          className={cn('group relative cursor-grab active:cursor-grabbing', selected && 'z-10')}
          style={{ width: 240, height: 150, userSelect: 'none' }}
        >
          <div
            className={cn(
              'relative flex h-full flex-col overflow-hidden rounded-md border-2 bg-card shadow-sm transition-colors',
              selected ? 'border-primary' : 'border-border hover:border-primary/40',
            )}
          >
            <div className="flex h-8 shrink-0 items-center gap-1.5 border-b bg-muted/30 px-2">
              {stats.isOnline ? (
                <Wifi className="h-3.5 w-3.5 shrink-0 text-primary" />
              ) : (
                <WifiOff className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
              )}
              <button
                className="nodrag min-w-0 flex-1 truncate text-left text-xs font-semibold hover:text-primary"
                title={displayName}
                onClick={(event) => {
                  event.stopPropagation()
                  router.push(`/wg/wireguard-detail?id=${id}`)
                }}
              >
                {displayName}
              </button>
              <Badge variant={stats.isOnline ? 'default' : 'secondary'} className="h-5 max-w-[102px] shrink-0 px-1.5 text-[9px]">
                <span className="truncate" title={statusText}>{statusText}</span>
              </Badge>
              <Server className="drag-handle h-3 w-3 shrink-0 text-muted-foreground" />
            </div>

            <div className="flex h-6 shrink-0 items-center justify-between gap-2 px-2 text-[10px]">
              <span className="min-w-0 truncate text-muted-foreground" title={secondary}>{secondary}</span>
              <span className="shrink-0 text-muted-foreground" title={kindLabel}>{kindLabel}</span>
            </div>

            <div className="flex h-5 shrink-0 items-center gap-1 px-2 text-[9px] text-muted-foreground">
              <span className="shrink-0">Endpoint</span>
              <span className="min-w-0 truncate font-mono" title={endpoint()}>{endpoint()}</span>
            </div>

            <div className="flex h-5 shrink-0 items-center gap-1 bg-muted/20 px-2 text-[9px] text-muted-foreground">
              <Network className="h-3 w-3 shrink-0" />
              <span className="min-w-0 truncate font-mono" title={virtualAddress}>{virtualAddress}</span>
            </div>

            <div className="flex h-6 shrink-0 items-center justify-between gap-1 px-2 text-[9px]">
              <span className="flex items-center gap-1" title={`${stats.peerCount} peers`}>
                <Activity className="h-3 w-3 text-muted-foreground" />
                <strong>{stats.peerCount}</strong> P
              </span>
              <span className="flex items-center gap-1 font-mono" title={`TX ${formatBytes(stats.totalTx)}`}>
                <TrendingUp className="h-3 w-3 text-muted-foreground" />
                {formatBytes(stats.totalTx)}
              </span>
              <span className="flex items-center gap-1 font-mono" title={`RX ${formatBytes(stats.totalRx)}`}>
                <TrendingDown className="h-3 w-3 text-muted-foreground" />
                {formatBytes(stats.totalRx)}
              </span>
            </div>

            <div className="flex h-6 shrink-0 items-center justify-between gap-2 border-t px-2 text-[9px] text-muted-foreground">
              <span className="flex min-w-0 items-center gap-1">
                <Clock className="h-3 w-3 shrink-0" />
                <span className="truncate" title={stats.lastHandshake ? new Date(stats.lastHandshake * 1000).toLocaleString() : '-'}>
                  {stats.lastHandshake ? new Date(stats.lastHandshake * 1000).toLocaleTimeString() : '-'}
                </span>
              </span>
              {tagText && <span className="max-w-[110px] truncate" title={tagText}>#{tagText}</span>}
            </div>

            {!connection.inProgress && (
              <Handle className="!h-2.5 !w-2.5 !border-2 !border-background !bg-primary" position={Position.Right} type="source" />
            )}
            {(!connection.inProgress || isTarget) && (
              <Handle
                className="!h-2.5 !w-2.5 !border-2 !border-background !bg-primary"
                position={Position.Left}
                type="target"
                isConnectableStart={false}
              />
            )}
          </div>
        </div>
      </ContextMenuTrigger>

      <ContextMenuContent className="w-48">
        <ContextMenuItem onClick={openTerminal} disabled={!clientId} className="gap-2">
          <Terminal className="h-4 w-4" />
          <span>{t('wg.contextMenu.openTerminal')}</span>
        </ContextMenuItem>
        <ContextMenuItem onClick={openLog} disabled={!clientId} className="gap-2">
          <FileText className="h-4 w-4" />
          <span>{t('wg.contextMenu.viewLogs')}</span>
        </ContextMenuItem>
      </ContextMenuContent>
    </ContextMenu>
  )
}

export default WGNodeComponent
