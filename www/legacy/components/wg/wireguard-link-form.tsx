"use client"

import { useState, useEffect, useRef, useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { toast } from 'sonner'
import { createWireGuardLink, updateWireGuardLink } from '@/api/wg'
import { CreateWireGuardLinkRequest, UpdateWireGuardLinkRequest } from '@/lib/pb/api_wg'
import { Endpoint, WireGuardConfig, WireGuardLink, WireGuardLinkDialMode } from '@/lib/pb/types_wg'
import { WireGuardSelector } from '../base/wireguard-selector'
import { EndpointSelector } from '../base/endpoint-selector'
import { buildWireGuardLinkPayload } from './wireguard-link-payload'

const formDialMode = (mode?: WireGuardLinkDialMode): WireGuardLinkDialMode => {
	if (mode === WireGuardLinkDialMode.ACTIVE || mode === WireGuardLinkDialMode.PASSIVE) return mode
	return WireGuardLinkDialMode.AUTO
}

export default function WireGuardLinkForm({ link, onSuccess, submitText }: { link?: WireGuardLink; onSuccess?: () => void; submitText?: string }) {
	const { t } = useTranslation()
	const [loading, setLoading] = useState(false)
	const [fromId, setFromId] = useState<number | undefined>(link?.fromWireguardId ?? undefined)
	const [toId, setToId] = useState<number | undefined>(link?.toWireguardId ?? undefined)
	const [upBw, setUpBw] = useState<number>(link?.upBandwidthMbps ?? 100)
	const [downBw, setDownBw] = useState<number>(link?.downBandwidthMbps ?? 100)
	const [latency, setLatency] = useState<number>(link?.latencyMs ?? 60)
	const [active, setActive] = useState<boolean>(link?.active ?? true)
	const [dialMode, setDialMode] = useState<WireGuardLinkDialMode>(formDialMode(link?.dialMode))
	const [toClientId, setToClientId] = useState<string>('')
	const [toEndpointId, setToEndpointId] = useState<number | undefined>(link?.toEndpoint?.id ?? undefined)
	// 记录上一次的 toId，用于检测切换目标节点
	const prevToIdRef = useRef<number | undefined>(link?.toWireguardId ?? undefined)

	// link 变化时同步表单状态，避免使用旧值
	useEffect(() => {
		setFromId(link?.fromWireguardId ?? undefined)
		setToId(link?.toWireguardId ?? undefined)
		setUpBw(link?.upBandwidthMbps ?? 100)
		setDownBw(link?.downBandwidthMbps ?? 100)
		setLatency(link?.latencyMs ?? 60)
		setActive(link?.active ?? true)
		const nextDialMode = formDialMode(link?.dialMode)
		setDialMode(nextDialMode)
		setToClientId('')
		setToEndpointId(nextDialMode === WireGuardLinkDialMode.ACTIVE ? link?.toEndpoint?.id ?? undefined : undefined)
		prevToIdRef.current = link?.toWireguardId ?? undefined
	}, [link?.id, link?.fromWireguardId, link?.toWireguardId, link?.upBandwidthMbps, link?.downBandwidthMbps, link?.latencyMs, link?.active, link?.dialMode, link?.toEndpoint?.id])

	const handleToWireGuardChange = useCallback((wireguard: WireGuardConfig | undefined) => {
		const nextToId = wireguard?.id
		if (prevToIdRef.current !== nextToId) {
			setToEndpointId(undefined)
		}
		prevToIdRef.current = nextToId
		setToClientId(wireguard?.clientId?.trim() ?? '')
	}, [])

	const handleDialModeChange = useCallback((value: string) => {
		const nextMode = Number(value) as WireGuardLinkDialMode
		setDialMode(nextMode)
		if (nextMode !== WireGuardLinkDialMode.ACTIVE) setToEndpointId(undefined)
	}, [])

	const onSubmit = useCallback(async () => {
		if (!fromId || !toId || fromId === toId) {
			toast.error(t('wg.linkForm.invalid'))
			return
		}
		if (dialMode === WireGuardLinkDialMode.ACTIVE && !toEndpointId) {
			toast.error(t('wg.linkForm.endpointRequired'))
			return
		}
		setLoading(true)
		try {
			const payload = buildWireGuardLinkPayload({
				fromWireguardId: fromId,
				toWireguardId: toId,
				upBandwidthMbps: upBw,
				downBandwidthMbps: downBw,
				latencyMs: latency,
				active,
				dialMode,
				toEndpointId,
			})
			const linkData = WireGuardLink.create({
				...payload,
				toEndpoint: Endpoint.create(payload.toEndpoint),
			})

			if (link?.id) {
				linkData.id = link.id
				await updateWireGuardLink(
					UpdateWireGuardLinkRequest.create({
						wireguardLink: linkData,
					}),
				)
			} else {
				await createWireGuardLink(
					CreateWireGuardLinkRequest.create({
						wireguardLink: linkData,
					}),
				)
			}
			toast.success(t('common.success'))
			onSuccess?.()
		} catch (e: any) {
			toast.error(e.message)
		} finally {
			setLoading(false)
		}
	}, [fromId, toId, upBw, downBw, latency, active, dialMode, toEndpointId, link?.id, t, onSuccess])

	return (
		<div className="space-y-3">
			<div className="grid grid-cols-2 gap-2">
				<div>
					<Label className="block text-sm mb-1">{t('wg.link.from')}</Label>
					<WireGuardSelector wireguardID={fromId} setWireguardID={setFromId} />
				</div>
				<div>
					<Label className="block text-sm mb-1">{t('wg.link.to')}</Label>
					<WireGuardSelector wireguardID={toId} setWireguardID={setToId} onWireGuardChange={handleToWireGuardChange} />
				</div>
			</div>
			<div>
				<Label className="block text-sm mb-1">{t('wg.link.dialMode')}</Label>
				<Select value={String(dialMode)} onValueChange={handleDialModeChange}>
					<SelectTrigger>
						<SelectValue />
					</SelectTrigger>
					<SelectContent>
						<SelectItem value={String(WireGuardLinkDialMode.AUTO)}>{t('wg.link.dialModeAuto')}</SelectItem>
						<SelectItem value={String(WireGuardLinkDialMode.ACTIVE)}>{t('wg.link.dialModeActive')}</SelectItem>
						<SelectItem value={String(WireGuardLinkDialMode.PASSIVE)}>{t('wg.link.dialModePassive')}</SelectItem>
					</SelectContent>
				</Select>
			</div>
			<div>
				<Label className="block text-sm mb-1">{t('wg.link.toEndpoint')}</Label>
				{dialMode !== WireGuardLinkDialMode.ACTIVE ? (
					<div className="text-sm text-muted-foreground p-2 border rounded-md">
						{dialMode === WireGuardLinkDialMode.AUTO ? t('wg.link.autoEndpoint') : t('wg.link.passiveEndpoint')}
					</div>
				) : toClientId ? (
					<EndpointSelector clientID={toClientId} endpointID={toEndpointId} setEndpointID={setToEndpointId} />
				) : (
					<div className="text-sm text-muted-foreground p-2 border rounded-md">{t('wg.link.selectToFirst')}</div>
				)}
			</div>
			<div className="grid grid-cols-3 gap-2">
				<div>
					<Label className="block text-sm mb-1">{t('wg.link.up_bw')}</Label>
					<Input value={upBw} onChange={(e) => setUpBw(Number(e.target.value))} />
				</div>
				<div>
					<Label className="block text-sm mb-1">{t('wg.link.down_bw')}</Label>
					<Input value={downBw} onChange={(e) => setDownBw(Number(e.target.value))} />
				</div>
				<div>
					<Label className="block text-sm mb-1">{t('wg.link.latency')}</Label>
					<Input value={latency} onChange={(e) => setLatency(Number(e.target.value))} />
				</div>
			</div>
			<div className="flex items-center gap-2">
				<Checkbox checked={active} onCheckedChange={(v) => setActive(!!v)} />
				<Label>{t('wg.link.active')}</Label>
			</div>
			<div className="flex justify-end gap-2 pt-2">
				<Button onClick={onSubmit} disabled={loading || !fromId || !toId || fromId === toId || (dialMode === WireGuardLinkDialMode.ACTIVE && !toEndpointId)}>{submitText ?? t('wg.linkForm.submit')}</Button>
			</div>
		</div>
	)
}
