'use client'

import React, { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { QRCodeSVG } from 'qrcode.react'
import { Copy, Download, Loader2, RefreshCw } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from '@/components/ui/accordion'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from '@/components/ui/alert-dialog'
import { getWireGuard, getExternalDeviceConf, rotateWireGuardKey } from '@/api/wg'
import { GetWireGuardRequest, GetExternalDeviceConfRequest, RotateWireGuardKeyRequest } from '@/lib/pb/api_wg'
import { wireGuardDownloadName, wireGuardLabel } from '@/lib/wg-display'
import { cn } from '@/lib/utils'

const PLACEHOLDER_PRIVATE_KEY = 'REPLACE_WITH_YOUR_PRIVATE_KEY'

const getErrorMessage = (err: unknown): string => {
  if (typeof err === 'string') return err
  if (err && typeof err === 'object' && 'message' in err && typeof (err as any).message === 'string') {
    return (err as any).message
  }
  return String(err)
}

export interface ExternalDeviceConfViewProps {
  wireguardId: number
  className?: string
}

export function ExternalDeviceConfView({ wireguardId, className }: ExternalDeviceConfViewProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [rotateOpen, setRotateOpen] = useState(false)

  const { data: wgData } = useQuery({
    queryKey: ['getWireGuard', wireguardId],
    queryFn: () => getWireGuard(GetWireGuardRequest.create({ id: wireguardId })),
    enabled: !!wireguardId,
  })
  const wgConfig = wgData?.wireguardConfig
  // publicKey 只在用户自备公钥(BYOK)模式下由后端写入;面板生成模式下该字段为空(biz/master/wg/external_device.go)。
  const isByok = !!wgConfig?.publicKey
  const deviceLabel = wireGuardLabel(wgConfig ?? {}, t('wg.display.nameUnavailable'))
  const downloadName = wireGuardDownloadName(wgConfig ?? {}, t('wg.display.nameUnavailable'))

  const {
    data: confData,
    isFetching: isConfFetching,
    refetch: refetchConf,
  } = useQuery({
    queryKey: ['getExternalDeviceConf', wireguardId],
    queryFn: () => getExternalDeviceConf(GetExternalDeviceConfRequest.create({ wireguardId })),
    enabled: !!wireguardId,
  })
  const conf = confData?.conf ?? ''
  const stale = confData?.stale ?? false
  const hasPlaceholderKey = conf.includes(PLACEHOLDER_PRIVATE_KEY)

  const { mutate: rotate, isPending: isRotating } = useMutation({
    mutationFn: () => rotateWireGuardKey(RotateWireGuardKeyRequest.create({ wireguardId })),
    onSuccess: (res) => {
      queryClient.setQueryData(['getExternalDeviceConf', wireguardId], { conf: res.conf, stale: false })
      toast.success(t('wg.externalDevice.success'))
      setRotateOpen(false)
    },
    onError: (err: unknown) => {
      toast.error(getErrorMessage(err))
      setRotateOpen(false)
    },
  })

  const handleCopy = async () => {
    if (!conf) return
    await navigator.clipboard.writeText(conf)
  }

  const handleDownload = () => {
    if (!conf) return
    const blob = new Blob([conf], { type: 'text/plain;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${downloadName}.conf`
    document.body.appendChild(a)
    a.click()
    a.remove()
    URL.revokeObjectURL(url)
  }

  return (
    <div className={cn('space-y-4', className)}>
      {stale && (
        <Alert>
          <AlertDescription>{t('wg.externalDevice.confStaleHint')}</AlertDescription>
        </Alert>
      )}
      {hasPlaceholderKey && (
        <Alert>
          <AlertDescription>{t('wg.externalDevice.privateKeyPlaceholderHint')}</AlertDescription>
        </Alert>
      )}

      <div className="flex flex-col items-center gap-4 sm:flex-row sm:items-start">
        <div className="flex shrink-0 flex-col items-center gap-2">
          {conf ? (
            <QRCodeSVG value={conf} size={256} />
          ) : (
            <div className="flex h-[256px] w-[256px] items-center justify-center rounded border text-muted-foreground">
              <Loader2 className="h-6 w-6 animate-spin" />
            </div>
          )}
          <p className="text-center text-xs text-muted-foreground">{t('wg.externalDevice.qrHint')}</p>
        </div>

        <div className="w-full flex-1 space-y-2">
          <p className="text-sm font-medium">{deviceLabel}</p>
          <div className="flex items-center justify-between gap-2">
            <span className="text-sm font-medium">{t('wg.externalDevice.confTitle')}</span>
            <div className="flex gap-2">
              <Button size="sm" variant="outline" onClick={() => refetchConf()} disabled={isConfFetching}>
                <RefreshCw className={cn('h-4 w-4', isConfFetching && 'animate-spin')} />
              </Button>
              <Button size="sm" variant="outline" onClick={handleCopy} disabled={!conf}>
                <Copy className="mr-1.5 h-4 w-4" />
                {t('wg.externalDevice.copy')}
              </Button>
              <Button size="sm" variant="outline" onClick={handleDownload} disabled={!conf}>
                <Download className="mr-1.5 h-4 w-4" />
                {t('wg.externalDevice.download')}
              </Button>
            </div>
          </div>
          <pre className="max-h-64 overflow-auto rounded border bg-muted p-3 text-xs">
            {conf || (isConfFetching ? t('common.loading') : '')}
          </pre>
        </div>
      </div>

      <div className="flex items-center justify-between rounded border p-3">
        <div className="space-y-0.5">
          <p className="text-sm font-medium">{t('wg.externalDevice.rotateKey')}</p>
          {isByok && (
            <p className="text-xs text-muted-foreground">{t('wg.externalDevice.rotateKeyByokUnsupported')}</p>
          )}
        </div>
        <AlertDialog open={rotateOpen} onOpenChange={setRotateOpen}>
          <AlertDialogTrigger asChild>
            <Button size="sm" variant="outline" disabled={isByok || isRotating}>
              {isRotating && <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />}
              {t('wg.externalDevice.rotateKey')}
            </Button>
          </AlertDialogTrigger>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>{t('wg.externalDevice.rotateKey')}</AlertDialogTitle>
              <AlertDialogDescription>{t('wg.externalDevice.rotateKeyConfirm')}</AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>{t('wg.common.cancel')}</AlertDialogCancel>
              <AlertDialogAction onClick={() => rotate()} disabled={isRotating}>
                {t('wg.common.confirm')}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      </div>

      <Accordion type="single" collapsible>
        <AccordionItem value="ios">
          <AccordionTrigger>iOS</AccordionTrigger>
          <AccordionContent className="whitespace-pre-line text-muted-foreground">
            {t('wg.externalDevice.guideIos')}
          </AccordionContent>
        </AccordionItem>
        <AccordionItem value="android">
          <AccordionTrigger>Android</AccordionTrigger>
          <AccordionContent className="whitespace-pre-line text-muted-foreground">
            {t('wg.externalDevice.guideAndroid')}
          </AccordionContent>
        </AccordionItem>
        <AccordionItem value="routeros">
          <AccordionTrigger>RouterOS</AccordionTrigger>
          <AccordionContent className="whitespace-pre-line text-muted-foreground">
            {t('wg.externalDevice.guideRouterOs')}
          </AccordionContent>
        </AccordionItem>
      </Accordion>
    </div>
  )
}

export default ExternalDeviceConfView
