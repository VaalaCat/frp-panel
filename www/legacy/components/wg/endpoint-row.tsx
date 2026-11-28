'use client'

import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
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
import { toast } from 'sonner'
import { MoreHorizontal } from 'lucide-react'
import { deleteEndpoint } from '@/api/wg'
import { DeleteEndpointRequest } from '@/lib/pb/api_wg'
import EndpointEditDialog from './endpoint-edit-dialog'
import { ColumnDef, Row } from '@tanstack/react-table'
import { EndpointTableSchema } from './endpoint-list'
import { Endpoint } from '@/lib/pb/types_wg'
import { useRouter } from 'next/router'
import { endpointOwnerLabel } from '@/lib/wg-display'

export function createEndpointColumns({ onChanged }: { onChanged?: () => void }): ColumnDef<EndpointTableSchema>[] {
  return [
    {
      accessorKey: 'address',
      header: function Header() {
        const { t } = useTranslation()
        return t('wg.endpointTable.address')
      },
      cell: ({ row }: { row: Row<EndpointTableSchema> }) => {
        // eslint-disable-next-line react-hooks/rules-of-hooks
        const router = useRouter()
        const address = row.original.address || '-'
        return (
            <Button
            variant="link"
            size="sm"
            className="h-auto max-w-[320px] justify-start px-0 font-mono"
            title={address}
            onClick={(event) => {
              event.preventDefault()
              event.stopPropagation()
                router.push({ pathname: '/wg/endpoint-detail', query: { id: row.original.id } })
              }}
            >
            <span className="truncate">{address}</span>
            </Button>
        )
      },
    },
    {
      accessorKey: 'type',
      header: function Header() {
        const { t } = useTranslation()
        return t('wg.endpointTable.type')
      },
      cell: ({ row }: { row: Row<EndpointTableSchema> }) => {
        return <span className="text-sm font-mono uppercase">{row.original.type || 'udp'}</span>
      },
    },
    {
      accessorKey: 'wireguardDisplayName',
      header: function Header() {
        const { t } = useTranslation()
        return t('wg.endpointTable.owner')
      },
      cell: ({ row }: { row: Row<EndpointTableSchema> }) => {
        // eslint-disable-next-line react-hooks/rules-of-hooks
        const router = useRouter()
        // eslint-disable-next-line react-hooks/rules-of-hooks
        const { t } = useTranslation()
        const ownerName = endpointOwnerLabel(
          row.original.wireguardDisplayName,
          t('wg.display.nameUnavailable'),
        )
        return row.original.origin.wireguardId ? (
          <Button
            variant="link"
            size="sm"
            className="h-auto max-w-[220px] justify-start px-0"
            title={ownerName}
            onClick={(e) => {
              e.preventDefault()
              e.stopPropagation()
              router.push(`/wg/wireguard-detail?id=${row.original.origin.wireguardId}`)
            }}
          >
            <span className="truncate">{ownerName}</span>
          </Button>
        ) : (
          <span className="block max-w-[220px] truncate text-sm text-muted-foreground" title={ownerName}>
            {ownerName}
          </span>
        )
      },
    },
    {
      id: 'actions',
      cell: ({ row }) => (
        <EndpointActions clientId={row.original.origin.clientId} endpoint={row.original.origin} onChanged={onChanged} />
      ),
    },
  ]
}

export default function EndpointActions({
  clientId,
  endpoint,
  onChanged,
}: {
  clientId: string
  endpoint: Endpoint
  onChanged?: () => void
}) {
  const { t } = useTranslation()
  const [openEdit, setOpenEdit] = useState(false)

  const onDelete = async () => {
    if (!endpoint.id) return
    try {
      await deleteEndpoint(DeleteEndpointRequest.create({ id: endpoint.id }))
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
            <Button variant="ghost" size="icon" aria-label={t('wg.endpointActions.title')}>
              <MoreHorizontal className="h-4 w-4" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuLabel>{t('wg.endpointActions.title')}</DropdownMenuLabel>
            <DropdownMenuItem
              onClick={(e) => {
                e.preventDefault()
                e.stopPropagation()
                setOpenEdit(true)
              }}
            >
              {t('wg.endpointActions.edit')}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DialogTrigger asChild>
              <DropdownMenuItem className="text-destructive">{t('wg.endpoint.delete')}</DropdownMenuItem>
            </DialogTrigger>
          </DropdownMenuContent>
        </DropdownMenu>

        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('wg.endpoint.delete')}</DialogTitle>
            <DialogDescription>{t('wg.endpointDelete.confirm')}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="outline">{t('common.cancel')}</Button>
            </DialogClose>
            <DialogClose asChild>
              <Button variant="destructive" onClick={onDelete}>
                {t('wg.endpoint.delete')}
              </Button>
            </DialogClose>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <EndpointEditDialog
        clientId={clientId}
        endpoint={endpoint}
        onSaved={onChanged}
        open={openEdit}
        onOpenChange={setOpenEdit}
      />
    </>
  )
}
