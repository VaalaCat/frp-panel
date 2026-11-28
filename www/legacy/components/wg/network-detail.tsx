'use client'

import React from 'react'
import { useSearchParams, useRouter } from 'next/navigation'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { getNetwork, deleteNetwork } from '@/api/wg'
import { GetNetworkRequest, DeleteNetworkRequest } from '@/lib/pb/api_wg'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import {
	Dialog,
	DialogClose,
	DialogContent,
	DialogDescription,
	DialogFooter,
	DialogHeader,
	DialogTitle,
	DialogTrigger,
} from '@/components/ui/dialog'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { toast } from 'sonner'
import { NetworkMembersTable } from './network-members-table'
import { useNetworkTopology } from './network/topology_hook'
import TopologyCanvas from './network/topology_canvas'
import TopologySidebar from './network/topology_sidebar'
import type { TopologyNode, WGEdge, WGNode } from './network/types'
import { Skeleton } from '@/components/ui/skeleton'
import NetworkForm from './network-form'
import RouteEventsTimeline from './route-events-timeline'
import { useNetworkHealth } from './network-health'
import DiagnoseDialog from './diagnose-dialog'
import { ROUTES } from '@/lib/routes'

const TAB_VALUES = ['overview', 'members', 'routeEvents', 'settings'] as const
type TabValue = (typeof TAB_VALUES)[number]

function HealthStat({ title, value, loading }: { title: string; value?: number; loading?: boolean }) {
	return (
		<div className="rounded-lg border bg-muted/40 p-3">
			<p className="text-xs uppercase tracking-wide text-muted-foreground">{title}</p>
			<div className="mt-2 text-lg font-semibold">{loading ? <Skeleton className="h-5 w-12" /> : value ?? '-'}</div>
		</div>
	)
}

const NetworkDetail: React.FC = () => {
	const params = useSearchParams()
	const router = useRouter()
	const { t } = useTranslation()
	const networkIdParam = params.get('networkId')
	const networkId = networkIdParam ? Number(networkIdParam) : undefined

	const tabParam = params.get('tab')
	const activeTab: TabValue = (TAB_VALUES as readonly string[]).includes(tabParam ?? '')
		? (tabParam as TabValue)
		: 'overview'

	const [nodes, setNodes] = React.useState<TopologyNode[]>([])
	const [edges, setEdges] = React.useState<WGEdge[]>([])
	const [spf, setSpf] = React.useState(true)
	const [selectedEdgeId, setSelectedEdgeId] = React.useState<string>()

	const { data, refetch } = useQuery({
		queryKey: ['getNetwork', networkId],
		queryFn: () => getNetwork(GetNetworkRequest.create({ id: networkId! })),
		enabled: !!networkId,
		refetchOnWindowFocus: false,
	})

	const { topology, isFetching: topologyLoading, refetch: refetchTopology } = useNetworkTopology(networkId, spf)
	const health = useNetworkHealth(networkId, activeTab === 'overview')

	React.useEffect(() => {
		setNodes((prev) => {
			const customNodes = prev.filter((n) => n.type !== 'wg')
			return [...topology.nodes, ...customNodes]
		})
		setEdges(topology.edges)
	}, [topology.nodes, topology.edges])

	const selectedEdge = React.useMemo(() => edges.find((edge) => edge.id === selectedEdgeId), [edges, selectedEdgeId])

	const network = data?.network
	const total = health.memberCount
	const online = health.onlineCount
	const healthReady = health.status === 'ready'
	const healthLoading = health.status === 'loading'
	const memberSummary = activeTab === 'overview' && healthReady
		? t('wg.networkDetail.memberSummary', { total, online })
		: undefined

	// tab 状态同步进 URL(?networkId=xxx&tab=xxx),用 replace 而非 push 避免每次切 tab
	// 都在浏览器历史里留一条记录;刷新页面时靠这个 query param 回到同一个 tab。
	const handleTabChange = (value: string) => {
		if (!networkId) return
		router.replace(`/wg/network-detail?networkId=${networkId}&tab=${value}`)
	}

	const handleDelete = async () => {
		if (!networkId) return
		try {
			await deleteNetwork(DeleteNetworkRequest.create({ id: networkId }))
			toast.success(t('common.success'))
			router.push('/wg/networks')
		} catch (error: any) {
			toast.error(error?.message ?? 'Error')
		}
	}

	if (!networkId) {
		return (
			<div className="p-6">
				<Card>
					<CardHeader>
						<CardTitle>{t('wg.networkDetail.invalid')}</CardTitle>
						<CardDescription>{t('wg.networkDetail.invalidDesc')}</CardDescription>
					</CardHeader>
				</Card>
			</div>
		)
	}

	return (
		<div className="space-y-6">
			<div className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
				<div className="space-y-1">
					<h1 className="text-2xl font-semibold">
						{network?.name || t('wg.networkDetail.titleFallback')}
					</h1>
					<p className="text-muted-foreground">
						{[
							network?.cidr,
							memberSummary,
						].filter(Boolean).join(' · ')}
					</p>
				</div>
				<Dialog>
					<div className="flex flex-wrap gap-2">
						<Button variant="outline" onClick={() => router.push('/wg/networks')}>
							{t('wg.networkDetail.back')}
						</Button>
						<DialogTrigger asChild>
							<Button variant="destructive">
								{t('wg.networkDetail.delete')}
							</Button>
						</DialogTrigger>
					</div>

					<DialogContent>
						<DialogHeader>
							<DialogTitle>{t('wg.networkDetail.delete')}</DialogTitle>
							<DialogDescription>{t('wg.networkDetail.deleteConfirm')}</DialogDescription>
						</DialogHeader>
						<DialogFooter>
							<DialogClose asChild>
								<Button variant="outline">
									{t('common.cancel')}
								</Button>
							</DialogClose>
							<DialogClose asChild>
								<Button variant="destructive" onClick={handleDelete}>
									{t('wg.networkDetail.delete')}
								</Button>
							</DialogClose>
						</DialogFooter>
					</DialogContent>
				</Dialog>
			</div>

			<Tabs value={activeTab} onValueChange={handleTabChange} className="space-y-4">
				<TabsList className="w-full flex flex-wrap">
					<TabsTrigger value="overview" className="flex-1 md:flex-none md:px-6">
						{t('wg.networkDetail.tabOverview')}
					</TabsTrigger>
					<TabsTrigger value="members" className="flex-1 md:flex-none md:px-6">
						{t('wg.networkDetail.tabMembers')}
					</TabsTrigger>
					<TabsTrigger value="routeEvents" className="flex-1 md:flex-none md:px-6">
						{t('wg.networkDetail.tabRouteEvents')}
					</TabsTrigger>
					<TabsTrigger value="settings" className="flex-1 md:flex-none md:px-6">
						{t('wg.networkDetail.tabSettings')}
					</TabsTrigger>
				</TabsList>

				<TabsContent value="overview" className="space-y-4">
					<Card>
						<CardHeader>
							<CardTitle>{t('wg.networkDetail.summaryTitle')}</CardTitle>
							<CardDescription>{t('wg.networkDetail.summaryDesc')}</CardDescription>
						</CardHeader>
						<CardContent className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
							<HealthStat title={t('wg.networkDetail.healthMembers')} value={healthReady ? health.memberCount : undefined} loading={healthLoading} />
							<HealthStat title={t('wg.networkDetail.healthOnline')} value={healthReady ? health.onlineCount : undefined} loading={healthLoading} />
							<HealthStat title={t('wg.networkDetail.healthExternal')} value={healthReady ? health.externalCount : undefined} loading={healthLoading} />
							<HealthStat
								title={t('wg.networkDetail.healthRouteChanges')}
								value={healthReady ? health.routeChanges24h : undefined}
								loading={healthLoading}
							/>
						</CardContent>
					</Card>

					<Card>
						<CardHeader className="flex flex-col md:flex-row md:items-center md:justify-between gap-2">
							<div>
								<CardTitle>{t('wg.topologySidebar.title')}</CardTitle>
								<CardDescription>{t('wg.networkDetail.topologyDesc')}</CardDescription>
							</div>
							<div className="flex gap-2">
								<Button variant="outline" onClick={() => refetchTopology()} disabled={topologyLoading}>
									{topologyLoading ? t('wg.topologyActions.loading') : t('wg.topologyActions.refresh')}
								</Button>
								<Button variant="outline" onClick={() => setSpf(!spf)} disabled={topologyLoading}>
									{spf ? t('wg.topologyActions.spf') : t('wg.topologyActions.full')}
								</Button>
								<DiagnoseDialog networkId={networkId}>
									<Button variant="outline">{t('wg.diagnose.entry')}</Button>
								</DiagnoseDialog>
							</div>
						</CardHeader>
						<CardContent className={selectedEdge ? "grid gap-4 md:grid-cols-[2fr_1fr]" : ""}>
							<div className="h-[700px] md:h-[800px] lg:h-[900px]">
								<TopologyCanvas
									data={{ nodes, edges }}
									onEdgeClick={setSelectedEdgeId}
									onPaneClick={() => setSelectedEdgeId(undefined)}
									setNodes={setNodes}
									setEdges={setEdges}
									onLinkCreated={() => refetchTopology()}
								/>
							</div>
							{selectedEdge && (
								<div>
									<TopologySidebar selectedEdge={selectedEdge} />
								</div>
							)}
						</CardContent>
					</Card>
				</TabsContent>

				<TabsContent value="members" className="space-y-4">
					<NetworkMembersTable networkId={networkId} />
				</TabsContent>

				<TabsContent value="routeEvents" className="space-y-4">
					<RouteEventsTimeline networkId={networkId} />
				</TabsContent>

				<TabsContent value="settings" className="space-y-4">
					<Card>
						<CardHeader>
							<CardTitle>{t('wg.networkEdit.title')}</CardTitle>
						</CardHeader>
						<CardContent>
							{network ? (
								<NetworkForm
									mode="edit"
									networkId={network.id}
									initial={{
										name: network.name,
										cidr: network.cidr,
										aclString: network.acl ? JSON.stringify(network.acl, null, 2) : '',
										routingPolicyOverride: network.routingPolicyOverride,
									}}
									disableFields={['cidr']}
									submitText={t('wg.networkEdit.submit') as string}
									onSuccess={() => {
										refetch()
										refetchTopology()
									}}
								/>
							) : (
								<Skeleton className="h-40 w-full" />
							)}
						</CardContent>
					</Card>

					<Card>
						<CardHeader>
							<CardTitle>{t('wg.networkDetail.linksTitle')}</CardTitle>
							<CardDescription>{t('wg.networkDetail.linksDesc')}</CardDescription>
						</CardHeader>
						<CardContent className="flex flex-wrap gap-4">
							<Button variant="link" className="px-0" onClick={() => router.push(ROUTES.wg.links)}>
								{t('wg.networkDetail.gotoLinks')}
							</Button>
							<Button variant="link" className="px-0" onClick={() => router.push(ROUTES.wg.endpoints)}>
								{t('wg.networkDetail.gotoEndpoints')}
							</Button>
						</CardContent>
					</Card>
				</TabsContent>
			</Tabs>
		</div>
	)
}

export default NetworkDetail
