"use client"

import React from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery, keepPreviousData } from '@tanstack/react-query'
import {
	getCoreRowModel,
	getExpandedRowModel,
	getPaginationRowModel,
	getSortedRowModel,
	getFilteredRowModel,
	useReactTable,
	SortingState,
	PaginationState,
	ColumnFiltersState,
	ExpandedState,
} from '@tanstack/react-table'
import { DataTable } from '@/components/base/data_table'
import { listWireGuards } from '@/api/wg'
import { ListWireGuardsRequest } from '@/lib/pb/api_wg'
import { WireGuardConfig } from '@/lib/pb/types_wg'
import { createMemberColumns, MemberExpandedRuntime } from './network-member-row'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { RotateCcw, Columns3 } from 'lucide-react'
import { DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import JoinNetworkWizard from './join-network-wizard'
import ExternalDeviceWizard from './external-device-wizard'

export type MemberRow = {
	id: number
	displayName: string
	interfaceName: string
	kind: 'managed' | 'external'
	backendType: string
	address: string
	clientId: string
	networkId?: number
	accessPointWgId?: number
	accessPointDisplayName: string
	confStale: boolean
	origin: WireGuardConfig
}

export function NetworkMembersTable({ networkId }: { networkId: number }) {
	const { t } = useTranslation()
	const [sorting, setSorting] = React.useState<SortingState>([])
	const [columnFilters, setColumnFilters] = React.useState<ColumnFiltersState>([])
	const [columnVisibility, setColumnVisibility] = React.useState<Record<string, boolean>>({})
	const [expanded, setExpanded] = React.useState<ExpandedState>({})
	const [{ pageIndex, pageSize }, setPagination] = React.useState<PaginationState>({ pageIndex: 0, pageSize: 10 })
	const [refreshKey, setRefreshKey] = React.useState(0)
	const [externalWizardOpen, setExternalWizardOpen] = React.useState(false)

	const { data, isFetching, refetch } = useQuery({
		queryKey: ['listWireGuards', 'membersTable', networkId, pageIndex, pageSize, refreshKey],
		queryFn: () => listWireGuards(ListWireGuardsRequest.create({ page: pageIndex + 1, pageSize, networkId })),
		placeholderData: keepPreviousData,
	})

	const rows: MemberRow[] = (data?.wireguardConfigs ?? []).map((w) => ({
		id: w.id!,
		displayName: w.displayName ?? '',
		interfaceName: w.interfaceName ?? '',
		kind: w.memberKind === 'external' ? 'external' : 'managed',
		backendType: w.backendType || 'embedded',
		address: w.localAddress ?? '',
		clientId: w.clientId ?? '',
		networkId: w.networkId,
		accessPointWgId: w.accessPointWgId,
		accessPointDisplayName: w.accessPointDisplayName ?? '',
		confStale: !!w.confStale,
		origin: w,
	}))

	const total = data?.total ?? 0

	const handleMutated = React.useCallback(() => {
		setRefreshKey((x) => x + 1)
	}, [])

	const columns = React.useMemo(() => createMemberColumns({ t, onChanged: handleMutated }), [t, handleMutated])

	const table = useReactTable({
		data: rows,
		columns,
		state: { sorting, pagination: { pageIndex, pageSize }, columnFilters, columnVisibility, expanded },
		// 按成员 id 而非行位置索引记 rowId,翻页/排序后展开状态不会错挪到同一位置的
		// 另一个成员上。
		getRowId: (row) => String(row.id),
		manualPagination: true,
		pageCount: Math.ceil(total / pageSize),
		onSortingChange: setSorting,
		onPaginationChange: setPagination,
		onColumnFiltersChange: setColumnFilters,
		onColumnVisibilityChange: setColumnVisibility,
		onExpandedChange: setExpanded,
		getRowCanExpand: () => true,
		getCoreRowModel: getCoreRowModel(),
		getFilteredRowModel: getFilteredRowModel(),
		getSortedRowModel: getSortedRowModel(),
		getPaginationRowModel: getPaginationRowModel(),
		getExpandedRowModel: getExpandedRowModel(),
	})

	const toolbar = (
		<div className="flex items-center gap-2">
			<DropdownMenu>
				<DropdownMenuTrigger asChild>
					<Button variant="outline" size="sm" className="gap-2">
						<Columns3 className="h-4 w-4" />
						{t('table.columns')}
					</Button>
				</DropdownMenuTrigger>
				<DropdownMenuContent align="end" className="min-w-[200px]">
					{table.getAllLeafColumns().map((column) => {
						if (!column.getCanHide()) return null
						return (
							<DropdownMenuCheckboxItem
								key={column.id}
								checked={column.getIsVisible()}
								onCheckedChange={(value) => column.toggleVisibility(!!value)}
							>
								{column.id}
							</DropdownMenuCheckboxItem>
						)
					})}
				</DropdownMenuContent>
			</DropdownMenu>
			<Button variant="outline" size="sm" onClick={() => refetch()} disabled={isFetching}>
				<RotateCcw className="h-4 w-4" />
			</Button>
			<JoinNetworkWizard networkId={networkId} onJoined={handleMutated} onSelectExternal={() => setExternalWizardOpen(true)}>
				<Button size="sm">{t('wg.members.addMember')}</Button>
			</JoinNetworkWizard>
			<Button size="sm" variant="outline" onClick={() => setExternalWizardOpen(true)}>
				{t('wg.members.addExternalDevice')}
			</Button>
			<ExternalDeviceWizard
				networkId={networkId}
				open={externalWizardOpen}
				onOpenChange={setExternalWizardOpen}
				onDone={handleMutated}
			/>
		</div>
	)

	return (
		<div className="grid gap-4 grid-cols-1">
			<Card>
				<CardHeader className="flex flex-col gap-4 md:flex-row md:items-center md:justify-between">
					<CardTitle>{t('wg.members.title')}</CardTitle>
					<div className="flex flex-wrap items-center gap-3">
						<Badge variant="secondary">{total}</Badge>
						{toolbar}
					</div>
				</CardHeader>
			</Card>
			<DataTable
				table={table}
				columns={columns}
				renderExpandedRow={(row) => <MemberExpandedRuntime row={row.original} />}
			/>
		</div>
	)
}
