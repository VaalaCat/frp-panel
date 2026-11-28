'use client'

import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronDown } from 'lucide-react'
import { listRouteEvents } from '@/api/wg'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { ListRouteEventsRequest, RouteEvent } from '@/lib/pb/api_wg'
import { parseRouteChangeSummary, routeMemberLabel, type RouteEdgeRef } from '@/lib/wg-display'

export default function RouteEventsTimeline({ networkId }: { networkId?: number }) {
	const { t } = useTranslation()
	const [events, setEvents] = useState<RouteEvent[]>([])
	const [wireguardDisplayNames, setWireguardDisplayNames] = useState<Record<number, string>>({})

	useEffect(() => {
		if (!networkId) return
		listRouteEvents(ListRouteEventsRequest.create({ networkId, limit: 50 }))
			.then((response) => {
				setEvents(response.events ?? [])
				setWireguardDisplayNames(response.wireguardDisplayNames ?? {})
			})
			.catch(() => {
				setEvents([])
				setWireguardDisplayNames({})
			})
	}, [networkId])

	const edgeText = (edge: RouteEdgeRef) => `${routeMemberLabel(
		edge.from,
		wireguardDisplayNames,
		t('wg.display.unnamedMember'),
		t('wg.display.deletedMember'),
	)} ↔ ${routeMemberLabel(
		edge.to,
		wireguardDisplayNames,
		t('wg.display.unnamedMember'),
		t('wg.display.deletedMember'),
	)}`

	const renderSummary = (event: RouteEvent) => {
		const summary = parseRouteChangeSummary(event.changeSummaryJson)
		const rawEdges = [
			...summary.added.map((edge) => `+ ${edge.from}↔${edge.to}`),
			...summary.removed.map((edge) => `- ${edge.from}↔${edge.to}`),
		].join(', ')

		return (
			<div className="min-w-[240px] space-y-2">
				<div className="flex flex-wrap gap-1">
					{summary.added.map((edge, index) => {
						const label = edgeText(edge)
						return (
							<Badge key={`a${index}`} variant="outline" className="max-w-[320px] text-green-600">
								<span className="truncate" title={label}>{t('wg.routeEvents.added')}: {label}</span>
							</Badge>
						)
					})}
					{summary.removed.map((edge, index) => {
						const label = edgeText(edge)
						return (
							<Badge key={`r${index}`} variant="outline" className="max-w-[320px] text-red-600">
								<span className="truncate" title={label}>{t('wg.routeEvents.removed')}: {label}</span>
							</Badge>
						)
					})}
				</div>
				<Collapsible>
					<CollapsibleTrigger asChild>
						<Button variant="ghost" size="sm" className="h-7 gap-1 px-0 text-xs text-muted-foreground">
							{t('wg.display.technicalInfo')}
							<ChevronDown className="h-3.5 w-3.5" />
						</Button>
					</CollapsibleTrigger>
					<CollapsibleContent className="space-y-1 text-xs text-muted-foreground">
						<p><span className="font-medium">{t('wg.routeEvents.planHash')}:</span> <span className="break-all font-mono">{event.planHash || '-'}</span></p>
						<p><span className="font-medium">{t('wg.routeEvents.rawEdgeIds')}:</span> <span className="break-all font-mono">{rawEdges || '-'}</span></p>
					</CollapsibleContent>
				</Collapsible>
			</div>
		)
	}

	return (
		<Card>
			<CardHeader>
				<CardTitle>{t('wg.routeEvents.title')}</CardTitle>
				<CardDescription>{t('wg.routeEvents.subtitle')}</CardDescription>
			</CardHeader>
			<CardContent>
				<Table>
					<TableHeader>
						<TableRow>
							<TableHead>{t('wg.routeEvents.time')}</TableHead>
							<TableHead>{t('wg.routeEvents.changes')}</TableHead>
						</TableRow>
					</TableHeader>
					<TableBody>
						{events.length === 0 && (
							<TableRow>
								<TableCell colSpan={2} className="text-muted-foreground">{t('wg.routeEvents.empty')}</TableCell>
							</TableRow>
						)}
						{events.map((event, index) => (
							<TableRow key={event.id ?? index}>
								<TableCell className="whitespace-nowrap align-top">
									{event.createdAtUnix !== undefined
										? new Date(Number(event.createdAtUnix) * 1000).toLocaleString()
										: '-'}
								</TableCell>
								<TableCell>{renderSummary(event)}</TableCell>
							</TableRow>
						))}
					</TableBody>
				</Table>
			</CardContent>
		</Card>
	)
}
