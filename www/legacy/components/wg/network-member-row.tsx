"use client"

import React, { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TFunction } from 'i18next'
import { ColumnDef } from '@tanstack/react-table'
import { useMutation, useQuery } from '@tanstack/react-query'
import { toast } from 'sonner'
import { ChevronDown, ChevronRight, MoreHorizontal, Loader2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Skeleton } from '@/components/ui/skeleton'
import {
	DropdownMenu,
	DropdownMenuContent,
	DropdownMenuItem,
	DropdownMenuLabel,
	DropdownMenuSeparator,
	DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
	Dialog,
	DialogClose,
	DialogContent,
	DialogDescription,
	DialogFooter,
	DialogHeader,
	DialogTitle,
} from '@/components/ui/dialog'
import {
	AlertDialog,
	AlertDialogAction,
	AlertDialogCancel,
	AlertDialogContent,
	AlertDialogDescription,
	AlertDialogFooter,
	AlertDialogHeader,
	AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import {
	deleteWireGuard,
	getWireGuardRuntime,
	listWireGuards,
	restartWireGuard,
	rotateWireGuardKey,
	updateWireGuard,
} from '@/api/wg'
import {
	DeleteWireGuardRequest,
	GetWireGuardRuntimeInfoRequest,
	ListWireGuardsRequest,
	RestartWireGuardRequest,
	RotateWireGuardKeyRequest,
	UpdateWireGuardRequest,
} from '@/lib/pb/api_wg'
import { WireGuardConfig } from '@/lib/pb/types_wg'
import WireGuardEditDialog from './wireguard-edit-dialog'
import WireGuardRuntimeCard from './wireguard-runtime-card'
import { ExternalDeviceConfView } from './external-device-conf'
import { filterAccessPointCandidates } from './access-point'
import { classifyMemberStatus } from './member-status'
import { memberRuntimeQueryKey } from './network-health'
import type { MemberRow } from './network-members-table'
import { wireGuardLabel, wireGuardSecondaryText } from '@/lib/wg-display'

const getErrorMessage = (err: unknown): string => {
	if (typeof err === 'string') return err
	if (err && typeof err === 'object' && 'message' in err && typeof (err as any).message === 'string') {
		return (err as any).message
	}
	return String(err)
}

export function createMemberColumns({
	t,
	onChanged,
}: {
	t: TFunction
	onChanged?: () => void
}): ColumnDef<MemberRow>[] {
	return [
		{
			id: 'expander',
			header: () => null,
			enableHiding: false,
			cell: ({ row }) => (
				<Button
					variant="ghost"
					size="icon"
					className="h-6 w-6"
					onClick={row.getToggleExpandedHandler()}
					aria-label={t('wg.members.expand') as string}
				>
					{row.getIsExpanded() ? <ChevronDown className="h-4 w-4" /> : <ChevronRight className="h-4 w-4" />}
				</Button>
			),
		},
		{
			accessorKey: 'displayName',
			meta: { label: 'wg.display.displayName' },
			header: () => t('wg.display.displayName'),
			cell: ({ row }) => {
				const memberName = wireGuardLabel(row.original, t('wg.display.unnamedMember'))
				const secondary = wireGuardSecondaryText({
					interfaceName: row.original.interfaceName,
					localAddress: row.original.address,
				})
				return (
					<div className="flex min-w-[220px] items-center gap-2">
						<Badge variant={row.original.kind === 'external' ? 'secondary' : 'outline'}>
							{row.original.kind === 'external' ? t('wg.members.kindExternal') : t('wg.members.kindManaged')}
						</Badge>
						<div className="min-w-0 max-w-[240px]">
							<p className="truncate font-medium" title={memberName}>{memberName}</p>
							{secondary && <p className="truncate text-xs text-muted-foreground" title={secondary}>{secondary}</p>}
							{row.original.kind === 'external' && row.original.accessPointDisplayName && (
								<p
									className="truncate text-xs text-muted-foreground"
									title={row.original.accessPointDisplayName}
								>
									{t('wg.externalDevice.accessPoint')}: {row.original.accessPointDisplayName}
								</p>
							)}
						</div>
					</div>
				)
			},
		},
		{
			id: 'backend',
			meta: { label: 'wg.joinWizard.backendType' },
			header: () => t('wg.joinWizard.backendType'),
			cell: ({ row }) => {
				if (row.original.kind === 'external') {
					return <span className="text-sm text-muted-foreground">—</span>
				}
				const backend = row.original.backendType || 'embedded'
				if (backend !== 'kernel') {
					return <Badge variant="outline">{backend}</Badge>
				}
				return (
					<TooltipProvider>
						<Tooltip delayDuration={200}>
							<TooltipTrigger asChild>
								<Badge variant="outline" className="cursor-help">
									{backend}
								</Badge>
							</TooltipTrigger>
							<TooltipContent>{t('wg.members.kernelNoWsHint')}</TooltipContent>
						</Tooltip>
					</TooltipProvider>
				)
			},
		},
		{
			accessorKey: 'address',
			meta: { label: 'wg.joinWizard.address' },
			header: () => t('wg.joinWizard.address'),
			cell: ({ row }) => <span className="text-sm font-mono">{row.original.address || '-'}</span>,
		},
		{
			id: 'status',
			meta: { label: 'wg.runtime.status' },
			header: () => t('wg.runtime.status'),
			cell: ({ row }) => <MemberStatusCell row={row.original} />,
		},
		{
			id: 'confStale',
			cell: ({ row }) =>
				row.original.kind === 'external' && row.original.confStale ? (
					<Badge variant="destructive">{t('wg.members.confStale')}</Badge>
				) : null,
		},
		{
			id: 'actions',
			cell: ({ row }) => <MemberActions row={row.original} onChanged={onChanged} />,
		},
	]
}

function MemberStatusCell({ row }: { row: MemberRow }) {
	const { t } = useTranslation()
	const { data, isError, isLoading } = useQuery({
		queryKey: memberRuntimeQueryKey(row.id),
		queryFn: () => getWireGuardRuntime(GetWireGuardRuntimeInfoRequest.create({ id: row.id })),
		staleTime: 30_000,
		retry: false,
	})

	if (isLoading) return <Skeleton className="h-5 w-16" />

	const status = classifyMemberStatus(row.kind, { isError, data })
	if (status === 'online') {
		return <Badge className="border-transparent bg-emerald-500 text-white hover:bg-emerald-500">{t('wg.members.statusOnline')}</Badge>
	}
	if (status === 'offline') {
		return <Badge variant="secondary">{t('wg.members.statusOffline')}</Badge>
	}
	return <Badge variant="outline">{t('wg.members.statusNoData')}</Badge>
}

// MemberExpandedRuntime 与状态列的 MemberStatusCell 共用同一个 queryKey
// (memberRuntimeQueryKey),行展开时不会触发额外的重复请求。
export function MemberExpandedRuntime({ row }: { row: MemberRow }) {
	const { data, isFetching, refetch } = useQuery({
		queryKey: memberRuntimeQueryKey(row.id),
		queryFn: () => getWireGuardRuntime(GetWireGuardRuntimeInfoRequest.create({ id: row.id })),
		staleTime: 30_000,
		retry: false,
	})
	return <WireGuardRuntimeCard runtime={data?.wgDeviceRuntimeInfo} loading={isFetching} onRefresh={() => refetch()} />
}

function MemberActions({ row, onChanged }: { row: MemberRow; onChanged?: () => void }) {
	const { t } = useTranslation()
	const [openEdit, setOpenEdit] = useState(false)
	const [openDelete, setOpenDelete] = useState(false)
	const [openReshowConfirm, setOpenReshowConfirm] = useState(false)
	const [openConf, setOpenConf] = useState(false)
	const [openRotateConfirm, setOpenRotateConfirm] = useState(false)
	const [openAccessPoint, setOpenAccessPoint] = useState(false)

	const onRestart = async () => {
		try {
			await restartWireGuard(RestartWireGuardRequest.create({ id: row.id }))
			toast.success(t('common.success'))
			onChanged?.()
		} catch (e: unknown) {
			toast.error(getErrorMessage(e))
		}
	}

	const onDelete = async () => {
		try {
			await deleteWireGuard(DeleteWireGuardRequest.create({ id: row.id }))
			toast.success(t('common.success'))
			onChanged?.()
		} catch (e: unknown) {
			toast.error(getErrorMessage(e))
		}
	}

	const { mutate: rotate, isPending: isRotating } = useMutation({
		mutationFn: () => rotateWireGuardKey(RotateWireGuardKeyRequest.create({ wireguardId: row.id })),
		onSuccess: () => {
			toast.success(t('wg.externalDevice.success'))
			setOpenRotateConfirm(false)
			onChanged?.()
			setOpenConf(true)
		},
		onError: (err: unknown) => {
			setOpenRotateConfirm(false)
			// 用户公钥(BYOK)模式下面板不持有私钥,后端会拒绝轮换(biz/master/wg/rotate_key.go);
			// 这是该操作唯一的常规失败原因,直接展示对应的友好文案而非原始错误串。
			toast.error(row.origin.publicKey ? t('wg.externalDevice.rotateKeyByokUnsupported') : getErrorMessage(err))
		},
	})

	return (
		<>
			<DropdownMenu>
				<DropdownMenuTrigger asChild>
					<Button variant="ghost" size="icon">
						<MoreHorizontal className="h-4 w-4" />
					</Button>
				</DropdownMenuTrigger>
				<DropdownMenuContent align="end">
					<DropdownMenuLabel>{t('wg.wireguardActions.title')}</DropdownMenuLabel>
					{row.kind === 'managed' ? (
						<>
							<DropdownMenuItem
								onClick={(e) => {
									e.preventDefault()
									e.stopPropagation()
									setOpenEdit(true)
								}}
							>
								{t('wg.wireguardActions.edit')}
							</DropdownMenuItem>
							<DropdownMenuItem
								onClick={(e) => {
									e.preventDefault()
									e.stopPropagation()
									onRestart()
								}}
							>
								{t('wg.wireguardActions.restart')}
							</DropdownMenuItem>
						</>
					) : (
						<>
							<DropdownMenuItem
								onClick={(e) => {
									e.preventDefault()
									e.stopPropagation()
									setOpenReshowConfirm(true)
								}}
							>
								{t('wg.externalDevice.reshowConf')}
							</DropdownMenuItem>
							<DropdownMenuItem
								onClick={(e) => {
									e.preventDefault()
									e.stopPropagation()
									setOpenRotateConfirm(true)
								}}
							>
								{t('wg.externalDevice.rotateKey')}
							</DropdownMenuItem>
							<DropdownMenuItem
								onClick={(e) => {
									e.preventDefault()
									e.stopPropagation()
									setOpenAccessPoint(true)
								}}
							>
								{t('wg.members.changeAccessPoint')}
							</DropdownMenuItem>
						</>
					)}
					<DropdownMenuSeparator />
					<DropdownMenuItem
						className="text-destructive"
						onClick={(e) => {
							e.preventDefault()
							e.stopPropagation()
							setOpenDelete(true)
						}}
					>
						{t('wg.wireguardActions.delete')}
					</DropdownMenuItem>
				</DropdownMenuContent>
			</DropdownMenu>

			<Dialog open={openDelete} onOpenChange={setOpenDelete}>
				<DialogContent>
					<DialogHeader>
						<DialogTitle>{t('wg.wireguardActions.delete')}</DialogTitle>
						<DialogDescription>{t('wg.wireguardDelete.confirm')}</DialogDescription>
					</DialogHeader>
					<DialogFooter>
						<DialogClose asChild>
							<Button variant="outline">{t('common.cancel')}</Button>
						</DialogClose>
						<DialogClose asChild>
							<Button variant="destructive" onClick={onDelete}>
								{t('wg.wireguardActions.delete')}
							</Button>
						</DialogClose>
					</DialogFooter>
				</DialogContent>
			</Dialog>

			{row.kind === 'managed' && (
				<WireGuardEditDialog clientId={row.clientId} wg={row.origin} open={openEdit} onOpenChange={setOpenEdit} onUpdated={onChanged} />
			)}

			{row.kind === 'external' && (
				<>
					<AlertDialog open={openReshowConfirm} onOpenChange={setOpenReshowConfirm}>
						<AlertDialogContent>
							<AlertDialogHeader>
								<AlertDialogTitle>{t('wg.externalDevice.reshowConf')}</AlertDialogTitle>
								<AlertDialogDescription>{t('wg.members.reshowConfirm')}</AlertDialogDescription>
							</AlertDialogHeader>
							<AlertDialogFooter>
								<AlertDialogCancel>{t('wg.common.cancel')}</AlertDialogCancel>
								<AlertDialogAction
									onClick={() => {
										setOpenReshowConfirm(false)
										setOpenConf(true)
									}}
								>
									{t('wg.common.confirm')}
								</AlertDialogAction>
							</AlertDialogFooter>
						</AlertDialogContent>
					</AlertDialog>

					<Dialog
						open={openConf}
						onOpenChange={(v) => {
							setOpenConf(v)
							// 视图挂载即会重新生成 conf 并清除 conf_stale 标记(external-device-conf.tsx),
							// 关闭时刷新行数据让徽章状态跟上。
							if (!v) onChanged?.()
						}}
					>
						<DialogContent className="sm:max-w-[680px] max-h-[90vh] overflow-y-auto">
							<DialogHeader>
								<DialogTitle>{wireGuardLabel(row.origin, t('wg.display.unnamedMember'))}</DialogTitle>
							</DialogHeader>
							<ExternalDeviceConfView wireguardId={row.id} />
						</DialogContent>
					</Dialog>

					<AlertDialog open={openRotateConfirm} onOpenChange={setOpenRotateConfirm}>
						<AlertDialogContent>
							<AlertDialogHeader>
								<AlertDialogTitle>{t('wg.externalDevice.rotateKey')}</AlertDialogTitle>
								<AlertDialogDescription>{t('wg.externalDevice.rotateKeyConfirm')}</AlertDialogDescription>
							</AlertDialogHeader>
							<AlertDialogFooter>
								<AlertDialogCancel>{t('wg.common.cancel')}</AlertDialogCancel>
								<AlertDialogAction onClick={() => rotate()} disabled={isRotating}>
									{isRotating && <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />}
									{t('wg.common.confirm')}
								</AlertDialogAction>
							</AlertDialogFooter>
						</AlertDialogContent>
					</AlertDialog>

					<ChangeAccessPointDialog row={row} open={openAccessPoint} onOpenChange={setOpenAccessPoint} onChanged={onChanged} />
				</>
			)}
		</>
	)
}

function ChangeAccessPointDialog({
	row,
	open,
	onOpenChange,
	onChanged,
}: {
	row: MemberRow
	open: boolean
	onOpenChange: (open: boolean) => void
	onChanged?: () => void
}) {
	const { t } = useTranslation()
	const [selected, setSelected] = useState<number | undefined>(row.accessPointWgId)
	const [submitting, setSubmitting] = useState(false)

	React.useEffect(() => {
		if (open) setSelected(row.accessPointWgId)
	}, [open, row.accessPointWgId])

	const { data } = useQuery({
		queryKey: ['listWireGuards', 'accessPointCandidates', row.networkId],
		queryFn: () => listWireGuards(ListWireGuardsRequest.create({ page: 1, pageSize: 200, networkId: row.networkId })),
		enabled: open && !!row.networkId,
	})
	const candidates = filterAccessPointCandidates(data?.wireguardConfigs ?? [])

	const onSubmit = async () => {
		if (!selected) return
		setSubmitting(true)
		try {
			// external 更新走后端白名单分支(biz/master/wg/external_device.go
			// updateExternalDevice):Name/AdvertisedRoutes/AdvertisedRoutesMasquerade/Tags
			// 都会被本次请求的值无条件覆盖,必须把现有值原样带上,否则会被清空。
			await updateWireGuard(
				UpdateWireGuardRequest.create({
					wireguardConfig: WireGuardConfig.create({
						id: row.id,
						interfaceName: row.origin.interfaceName,
						tags: row.origin.tags,
						advertisedRoutes: row.origin.advertisedRoutes,
						advertisedRoutesMasquerade: row.origin.advertisedRoutesMasquerade,
						accessPointWgId: selected,
					}),
				}),
			)
			toast.success(t('common.success'))
			onChanged?.()
			onOpenChange(false)
		} catch (e: unknown) {
			toast.error(getErrorMessage(e))
		} finally {
			setSubmitting(false)
		}
	}

	return (
		<Dialog open={open} onOpenChange={onOpenChange}>
			<DialogContent>
				<DialogHeader>
					<DialogTitle>{t('wg.members.changeAccessPoint')}</DialogTitle>
				</DialogHeader>
				<Select value={selected ? String(selected) : ''} onValueChange={(v) => setSelected(Number(v))}>
					<SelectTrigger>
						<SelectValue placeholder={t('wg.externalDevice.accessPoint') as string} />
					</SelectTrigger>
					<SelectContent>
						{candidates.map((w) => (
							<SelectItem key={w.id} value={String(w.id)}>
								{[
									wireGuardLabel(w, t('wg.display.unnamedMember')),
									wireGuardSecondaryText(w),
								].filter(Boolean).join(' / ')}
							</SelectItem>
						))}
					</SelectContent>
				</Select>
				<DialogFooter>
					<Button variant="outline" onClick={() => onOpenChange(false)}>
						{t('common.cancel')}
					</Button>
					<Button onClick={onSubmit} disabled={submitting || !selected}>
						{submitting && <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />}
						{t('wg.common.confirm')}
					</Button>
				</DialogFooter>
			</DialogContent>
		</Dialog>
	)
}
