import { ColumnDef, Row } from '@tanstack/react-table'
import { WireGuardTableSchema } from './wireguard-list'
import { useTranslation } from 'react-i18next'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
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
	DialogTrigger,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { deleteWireGuard, getWireGuardRuntime, restartWireGuard } from '@/api/wg'
import { DeleteWireGuardRequest, GetWireGuardRuntimeInfoRequest, RestartWireGuardRequest } from '@/lib/pb/api_wg'
import { toast } from 'sonner'
import WireGuardEditDialog from './wireguard-edit-dialog'
import { MoreHorizontal } from 'lucide-react'
import { WireGuardConfig } from '@/lib/pb/types_wg'
import { useRouter } from 'next/router'
import { Badge } from '@/components/ui/badge'
import { Skeleton } from '@/components/ui/skeleton'
import { wireGuardLabel, wireGuardSecondaryText } from '@/lib/wg-display'
import { createPromiseLimiter } from '@/lib/promise-limiter'
import { classifyMemberStatus } from './member-status'
import { memberRuntimeQueryKey } from './network-health'

const limitWireGuardRuntime = createPromiseLimiter(4)

export const WireGuardColumns: ColumnDef<WireGuardTableSchema>[] = [
	{
    accessorKey: 'displayName',
    meta: { label: 'wg.wireguardList.displayName' },
		header: function Header() {
			const { t } = useTranslation()
      return t('wg.wireguardList.displayName')
		},
		cell: function Cell({ row }: { row: Row<WireGuardTableSchema> }) {
			const router = useRouter()
			const { t } = useTranslation()
      const displayName = wireGuardLabel(row.original, t('wg.display.unnamedMember'))
			return (
					<Button
          variant="link"
          size="sm"
          className="h-auto max-w-[240px] justify-start px-0"
          title={displayName}
          onClick={(event) => {
            event.preventDefault()
            event.stopPropagation()
							router.push(`/wg/wireguard-detail?id=${row.original.id}`)
						}}
					>
          <span className="truncate">{displayName}</span>
					</Button>
			)
		},
	},
	{
    accessorKey: 'interfaceName',
    meta: { label: 'wg.wireguardList.interfaceAndAddress' },
		header: function Header() {
			const { t } = useTranslation()
      return t('wg.wireguardList.interfaceAndAddress')
	},
    cell: ({ row }) => {
      const secondaryText = wireGuardSecondaryText(row.original)
      return secondaryText ? (
        <span className="block max-w-[280px] truncate text-sm text-muted-foreground" title={secondaryText}>
          {secondaryText}
        </span>
      ) : (
        <span className="text-sm text-muted-foreground">-</span>
      )
		},
	},
	{
    accessorKey: 'networkName',
    meta: { label: 'wg.wireguardList.network' },
		header: function Header() {
			const { t } = useTranslation()
      return t('wg.wireguardList.network')
		},
		cell: function Cell({ row }: { row: Row<WireGuardTableSchema> }) {
			const router = useRouter()
			const { t } = useTranslation()
      const networkName = row.original.networkName.trim()
      return row.original.networkId && networkName ? (
				<Button
					variant="link"
					size="sm"
          className="h-auto max-w-[220px] justify-start px-0"
          title={networkName}
					onClick={(e) => {
						e.preventDefault()
						e.stopPropagation()
						router.push(`/wg/network-detail?networkId=${row.original.networkId}`)
					}}
				>
          <span className="truncate">{networkName}</span>
				</Button>
			) : (
				<span className="text-sm text-muted-foreground">{t('wg.interface.network_unassigned')}</span>
			)
		},
	},
	{
    accessorKey: 'memberKind',
    meta: { label: 'wg.joinWizard.stepType' },
		header: function Header() {
			const { t } = useTranslation()
      return t('wg.joinWizard.stepType')
		},
    cell: ({ row }) => (
      <Badge variant={row.original.memberKind === 'external' ? 'secondary' : 'outline'}>
        {row.original.memberKind === 'external' ? <MemberKindExternal /> : <MemberKindManaged />}
      </Badge>
    ),
		},
  {
    id: 'status',
    meta: { label: 'wg.runtime.status' },
    header: function Header() {
      const { t } = useTranslation()
      return t('wg.runtime.status')
    },
    cell: ({ row }) => <WireGuardStatus row={row.original} />,
	},
	{
		id: 'actions',
    enableHiding: false,
    cell: ({ row, table }) => (
      <WireGuardActions
        clientId={row.original.origin.clientId}
        wg={row.original.origin}
        onChanged={(table.options.meta as any)?.onChanged}
      />
    ),
	},
]

function MemberKindExternal() {
  const { t } = useTranslation()
  return t('wg.members.kindExternal')
}

function MemberKindManaged() {
  const { t } = useTranslation()
  return t('wg.members.kindManaged')
}

function WireGuardStatus({ row }: { row: WireGuardTableSchema }) {
  const { t } = useTranslation()
  const { data, isError, isLoading } = useQuery({
    queryKey: memberRuntimeQueryKey(row.id),
    queryFn: ({ signal }) =>
      limitWireGuardRuntime(
        () => getWireGuardRuntime(GetWireGuardRuntimeInfoRequest.create({ id: row.id })),
        signal,
      ),
    staleTime: 30_000,
    retry: false,
  })

  if (isLoading) return <Skeleton className="h-5 w-16" />
  const status = classifyMemberStatus(row.memberKind, { isError, data })
  if (status === 'online') return <Badge>{t('wg.members.statusOnline')}</Badge>
  if (status === 'offline') return <Badge variant="secondary">{t('wg.members.statusOffline')}</Badge>
  return <Badge variant="outline">{t('wg.members.statusNoData')}</Badge>
}

function WireGuardActions({
  clientId,
  wg,
  onChanged,
}: {
  clientId: string
  wg: WireGuardConfig
  onChanged?: () => void
}) {
	const { t } = useTranslation()
	const [openEdit, setOpenEdit] = useState(false)
	const onRestart = async () => {
		if (!wg.id) return
		try {
			await restartWireGuard(RestartWireGuardRequest.create({ id: wg.id }))
			toast.success(t('common.success'))
			onChanged?.()
		} catch (e: any) {
			toast.error(e.message)
		}
	}
	const onDelete = async () => {
		if (!wg.id) return
		try {
			await deleteWireGuard(DeleteWireGuardRequest.create({ id: wg.id }))
			toast.success(t('common.success'))
			onChanged?.()
		} catch (e: any) {
			toast.error(e.message)
		}
	}
	return (
		<>
			<Dialog>
				<DropdownMenu>
					<DropdownMenuTrigger asChild>
						<Button variant="ghost" size="icon" aria-label={t('wg.wireguardActions.title')}>
							<MoreHorizontal className="h-4 w-4" />
						</Button>
					</DropdownMenuTrigger>
					<DropdownMenuContent align="end">
						<DropdownMenuLabel>{t('wg.wireguardActions.title')}</DropdownMenuLabel>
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
						<DropdownMenuSeparator />
						<DialogTrigger asChild>
              <DropdownMenuItem className="text-destructive">{t('wg.wireguardActions.delete')}</DropdownMenuItem>
						</DialogTrigger>
					</DropdownMenuContent>
				</DropdownMenu>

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
      <WireGuardEditDialog
        clientId={clientId}
        wg={wg}
        onUpdated={onChanged}
        open={openEdit}
        onOpenChange={setOpenEdit}
      />
		</>
	)
}
