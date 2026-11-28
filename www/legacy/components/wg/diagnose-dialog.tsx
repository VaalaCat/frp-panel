'use client'

import React from 'react'
import { useTranslation } from 'react-i18next'
import { useMutation, useQuery } from '@tanstack/react-query'
import { toast } from 'sonner'
import { CheckCircle2, ChevronDown, ChevronRight, Loader2 } from 'lucide-react'
import {
	Dialog,
	DialogContent,
	DialogFooter,
	DialogHeader,
	DialogTitle,
	DialogTrigger,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Checkbox } from '@/components/ui/checkbox'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { diagnoseNetwork, listWireGuards } from '@/api/wg'
import { DiagnoseNetworkRequest, DiagnoseNetworkResponse, ListWireGuardsRequest } from '@/lib/pb/api_wg'
import { WGDiagnoseResult, WireGuardConfig } from '@/lib/pb/types_wg'
import { routeMemberDisplayLabel, wireGuardLabel } from '@/lib/wg-display'

const getErrorMessage = (err: unknown): string => {
	if (typeof err === 'string') return err
	if (err && typeof err === 'object' && 'message' in err && typeof (err as any).message === 'string') {
		return (err as any).message
	}
	return String(err)
}

// localAddress/next_hop_virtual_ip 两端格式不同(前者是 CIDR "x.x.x.x/nn",后者是裸 IP,
// 见 biz/master/wg/diagnose.go:140 vs models/wireguard.go:126)——比较前统一去掉前缀。
const stripCidr = (addr?: string) => (addr ? addr.split('/')[0] : addr)

const DIAGNOSE_KINDS = ['ping', 'path', 'port'] as const
type DiagnoseKind = (typeof DIAGNOSE_KINDS)[number]
type KindsState = Record<DiagnoseKind, boolean>

const findResult = (results: WGDiagnoseResult[] | undefined, kind: DiagnoseKind) =>
	results?.find((r) => r.kind === kind)

export default function DiagnoseDialog({
	networkId,
	children,
}: {
	networkId?: number
	children: React.ReactNode
}) {
	const { t } = useTranslation()
	const [open, setOpen] = React.useState(false)
	const [srcId, setSrcId] = React.useState<number | undefined>(undefined)
	const [dstId, setDstId] = React.useState<number | undefined>(undefined)
	const [kinds, setKinds] = React.useState<KindsState>({ ping: true, path: true, port: false })
	const [port, setPort] = React.useState('')
	const [result, setResult] = React.useState<DiagnoseNetworkResponse>()
	const [submittedKinds, setSubmittedKinds] = React.useState<KindsState>()

	React.useEffect(() => {
		if (!open) {
			setSrcId(undefined)
			setDstId(undefined)
			setKinds({ ping: true, path: true, port: false })
			setPort('')
			setResult(undefined)
			setSubmittedKinds(undefined)
		}
	}, [open])

	const { data: membersData } = useQuery({
		queryKey: ['listWireGuards', 'diagnose', networkId],
		queryFn: () => listWireGuards(ListWireGuardsRequest.create({ page: 1, pageSize: 500, networkId })),
		enabled: open && !!networkId,
	})
	const members = React.useMemo(() => membersData?.wireguardConfigs ?? [], [membersData])
	const memberById = React.useMemo(() => new Map(members.map((m) => [m.id, m])), [members])
	// spec §8:external 只能作诊断目标,不能作为发起诊断的源(它不接收下发)。
	const srcCandidates = members.filter((m) => m.memberKind !== 'external')
	const dstCandidates = members.filter((m) => m.id !== srcId)
	const memberOptionLabel = (member: WireGuardConfig) => [
		wireGuardLabel(member, t('wg.display.nameUnavailable')),
		member.localAddress?.trim(),
	].filter(Boolean).join(' · ')

	const findMemberByVirtualIp = React.useCallback(
		(ip?: string): WireGuardConfig | undefined => {
			if (!ip) return undefined
			return members.find((m) => stripCidr(m.localAddress) === ip)
		},
		[members],
	)

	const mutation = useMutation({
		mutationFn: (req: DiagnoseNetworkRequest) => diagnoseNetwork(req),
		onSuccess: (res) => setResult(res),
		onError: (err: unknown) => toast.error(getErrorMessage(err)),
	})

	const selectedKinds = DIAGNOSE_KINDS.filter((k) => kinds[k])
	const canSubmit = !!networkId && !!srcId && !!dstId && selectedKinds.length > 0 && (!kinds.port || Number(port) > 0)

	const onSubmit = () => {
		if (!networkId || !srcId || !dstId) return
		setSubmittedKinds(kinds)
		mutation.mutate(
			DiagnoseNetworkRequest.create({
				networkId,
				srcWireguardId: srcId,
				dstWireguardId: dstId,
				kinds: selectedKinds,
				port: kinds.port ? Number(port) : undefined,
			}),
		)
	}

	const colCount =
		2 + (submittedKinds?.ping ? 1 : 0) + (submittedKinds?.port ? 1 : 0) + (submittedKinds?.path ? 1 : 0)

	return (
		<Dialog open={open} onOpenChange={setOpen}>
			<DialogTrigger asChild>{children}</DialogTrigger>
			<DialogContent className="sm:max-w-[820px] max-h-[90vh] overflow-y-auto">
				<DialogHeader>
					<DialogTitle>{t('wg.diagnose.title')}</DialogTitle>
				</DialogHeader>

				<div className="grid gap-4 sm:grid-cols-2">
					<div className="space-y-1.5">
						<Label>{t('wg.diagnose.src')}</Label>
						<Select
							value={srcId ? String(srcId) : ''}
							onValueChange={(v) => {
								const id = Number(v)
								setSrcId(id)
								if (dstId === id) setDstId(undefined)
							}}
						>
							<SelectTrigger>
								<SelectValue placeholder={t('selector.common.placeholder') as string} />
							</SelectTrigger>
							<SelectContent>
								{srcCandidates.map((m) => (
									<SelectItem key={m.id} value={String(m.id)}>
										<span className="block max-w-[320px] truncate" title={memberOptionLabel(m)}>{memberOptionLabel(m)}</span>
									</SelectItem>
								))}
							</SelectContent>
						</Select>
					</div>
					<div className="space-y-1.5">
						<Label>{t('wg.diagnose.dst')}</Label>
						<Select value={dstId ? String(dstId) : ''} onValueChange={(v) => setDstId(Number(v))}>
							<SelectTrigger>
								<SelectValue placeholder={t('selector.common.placeholder') as string} />
							</SelectTrigger>
							<SelectContent>
								{dstCandidates.map((m) => (
									<SelectItem key={m.id} value={String(m.id)}>
										<span className="block max-w-[320px] truncate" title={memberOptionLabel(m)}>{memberOptionLabel(m)}</span>
									</SelectItem>
								))}
							</SelectContent>
						</Select>
					</div>
				</div>

				<div className="space-y-2">
					<Label>{t('wg.diagnose.kinds')}</Label>
					<div className="flex flex-wrap items-center gap-4">
						<Label className="flex items-center gap-2 text-sm font-normal">
							<Checkbox checked={kinds.ping} onCheckedChange={(c) => setKinds((k) => ({ ...k, ping: !!c }))} />
							{t('wg.diagnose.kindPing')}
						</Label>
						<Label className="flex items-center gap-2 text-sm font-normal">
							<Checkbox checked={kinds.path} onCheckedChange={(c) => setKinds((k) => ({ ...k, path: !!c }))} />
							{t('wg.diagnose.kindPath')}
						</Label>
						<Label className="flex items-center gap-2 text-sm font-normal">
							<Checkbox checked={kinds.port} onCheckedChange={(c) => setKinds((k) => ({ ...k, port: !!c }))} />
							{t('wg.diagnose.kindPort')}
						</Label>
						{kinds.port && (
							<Input
								type="number"
								min={1}
								max={65535}
								className="w-28"
								placeholder={t('wg.diagnose.port') as string}
								value={port}
								onChange={(e) => setPort(e.target.value)}
							/>
						)}
					</div>
				</div>

				<div className="space-y-3">
					{mutation.isPending && (
						<div className="flex items-center justify-center gap-2 py-6 text-sm text-muted-foreground">
							<Loader2 className="h-4 w-4 animate-spin" />
							{t('wg.diagnose.running')}
						</div>
					)}

					{!mutation.isPending && !result && (
						<p className="py-4 text-center text-sm text-muted-foreground">{t('wg.diagnose.noResult')}</p>
					)}

					{!mutation.isPending && result && result.expectedPath.length === 0 && (
						<Alert variant="destructive">
							<AlertDescription>{t('wg.diagnose.unreachablePlanned')}</AlertDescription>
						</Alert>
					)}

					{!mutation.isPending && result && result.expectedPath.length > 0 && (
						<>
							<div>
								<Label className="mb-1.5 block">{t('wg.diagnose.expectedPath')}</Label>
								<div className="flex flex-wrap items-center gap-1 rounded-md border bg-muted/30 p-2 text-sm">
									{result.expectedPath.map((id, idx) => {
										const label = routeMemberDisplayLabel(
											id,
											result.wireguardDisplayNames ?? {},
											memberById.get(id),
											t('wg.display.unnamedMember'),
											t('wg.display.deletedMember'),
										)
										return (
											<React.Fragment key={`${id}-${idx}`}>
												{idx > 0 && <ChevronRight className="h-3.5 w-3.5 text-muted-foreground" />}
												<span className="max-w-[200px] truncate" title={label}>{label}</span>
											</React.Fragment>
										)
									})}
								</div>
							</div>

							<Table>
								<TableHeader>
									<TableRow>
										<TableHead>{t('wg.diagnose.hop')}</TableHead>
										<TableHead>{t('wg.diagnose.dispatchError')}</TableHead>
										{submittedKinds?.ping && (
											<TableHead>
												{t('wg.diagnose.kindPing')} {t('wg.diagnose.rtt')}
											</TableHead>
										)}
										{submittedKinds?.port && (
											<TableHead>
												{t('wg.diagnose.kindPort')} {t('wg.diagnose.rtt')}
											</TableHead>
										)}
										{submittedKinds?.path && <TableHead>{t('wg.diagnose.nextHop')}</TableHead>}
									</TableRow>
								</TableHeader>
								<TableBody>
									{result.hops.length === 0 && (
										<TableRow>
											<TableCell colSpan={colCount} className="text-center text-sm text-muted-foreground">
												{t('wg.diagnose.noResult')}
											</TableCell>
										</TableRow>
									)}
									{result.hops.map((hop) => {
										const hopId = hop.wireguardId
										const pingR = findResult(hop.results, 'ping')
										const portR = findResult(hop.results, 'port')
										const pathR = findResult(hop.results, 'path')

										const idx = hopId !== undefined ? result.expectedPath.indexOf(hopId) : -1
										const expectedNextId =
											idx >= 0 && idx + 1 < result.expectedPath.length ? result.expectedPath[idx + 1] : undefined
										const expectedNextIp =
											expectedNextId !== undefined ? stripCidr(memberById.get(expectedNextId)?.localAddress) : undefined
										const pathOk = !!pathR?.ok
										const isExpected = pathOk && !!expectedNextIp && pathR!.nextHopVirtualIp === expectedNextIp
										const nextHopMember = pathOk ? findMemberByVirtualIp(pathR!.nextHopVirtualIp) : undefined
										const hopMember = hopId !== undefined ? memberById.get(hopId) : undefined
										const hopDisplayName = wireGuardLabel(
											{ displayName: hop.wireguardDisplayName?.trim() || hopMember?.displayName },
											t('wg.display.nameUnavailable'),
										)
										const nextHopDisplayName = nextHopMember
											? wireGuardLabel(nextHopMember, t('wg.display.nameUnavailable'))
											: pathR?.nextHopVirtualIp

										return (
											<TableRow key={hopId ?? hop.virtualIp}>
												<TableCell className="min-w-[180px] align-top">
													<p className="max-w-[220px] truncate font-medium" title={hopDisplayName}>{hopDisplayName}</p>
													<Collapsible>
														<CollapsibleTrigger asChild>
															<Button variant="ghost" size="sm" className="h-7 gap-1 px-0 text-xs text-muted-foreground">
																{t('wg.display.technicalInfo')}
																<ChevronDown className="h-3.5 w-3.5" />
															</Button>
														</CollapsibleTrigger>
														<CollapsibleContent className="max-w-[260px] space-y-1 break-all font-mono text-xs text-muted-foreground">
															{hopId !== undefined && <p>ID: {hopId}</p>}
															{hopMember?.clientId && <p>{t('wg.endpointDetail.clientId')}: {hopMember.clientId}</p>}
															{hopMember?.publicKey && <p>{t('wg.externalDevice.publicKey')}: {hopMember.publicKey}</p>}
														</CollapsibleContent>
													</Collapsible>
												</TableCell>
												<TableCell>
													{hop.error ? (
														<Badge variant="destructive">
															{t('wg.diagnose.dispatchError')}: {hop.error}
														</Badge>
													) : (
														<CheckCircle2 className="h-4 w-4 text-green-600" />
													)}
												</TableCell>
												{submittedKinds?.ping && (
													<TableCell>
														{hop.error || !pingR ? (
															<span className="text-xs text-muted-foreground">{t('wg.diagnose.noResult')}</span>
														) : pingR.ok ? (
															`${pingR.rttMs} ms`
														) : (
															<span className="text-xs text-destructive">{pingR.error}</span>
														)}
													</TableCell>
												)}
												{submittedKinds?.port && (
													<TableCell>
														{hop.error || !portR ? (
															<span className="text-xs text-muted-foreground">{t('wg.diagnose.noResult')}</span>
														) : portR.ok ? (
															`${portR.rttMs} ms`
														) : (
															<span className="text-xs text-destructive">{portR.error}</span>
														)}
													</TableCell>
												)}
												{submittedKinds?.path && (
													<TableCell>
														{hop.error || !pathR ? (
															<span className="text-xs text-muted-foreground">{t('wg.diagnose.noResult')}</span>
														) : pathR.ok ? (
															<div className="flex flex-col items-start gap-1">
																<span className="max-w-[180px] truncate" title={nextHopDisplayName}>{nextHopDisplayName}</span>
																<Badge
																	variant="outline"
																	className={
																		isExpected
																			? 'border-green-600 text-green-600'
																			: 'border-yellow-600 text-yellow-600'
																	}
																>
																	{isExpected ? t('wg.diagnose.hopExpected') : t('wg.diagnose.hopUnexpected')}
																</Badge>
															</div>
														) : (
															<span className="text-xs text-destructive">{pathR.error}</span>
														)}
													</TableCell>
												)}
											</TableRow>
										)
									})}
								</TableBody>
							</Table>
						</>
					)}
				</div>

				<DialogFooter>
					<Button variant="outline" onClick={() => setOpen(false)}>
						{t('common.cancel')}
					</Button>
					<Button onClick={onSubmit} disabled={!canSubmit || mutation.isPending}>
						{mutation.isPending && <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />}
						{mutation.isPending ? t('wg.diagnose.running') : t('wg.diagnose.run')}
					</Button>
				</DialogFooter>
			</DialogContent>
		</Dialog>
	)
}
