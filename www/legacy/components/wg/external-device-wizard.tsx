'use client'

import React, { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { KeyRound, Loader2, Wand2 } from 'lucide-react'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Card, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Form, FormField, FormItem, FormLabel, FormControl, FormMessage } from '@/components/ui/form'
import StringListInput from '@/components/base/list-input'
import { createWireGuard, listNetworks, listWireGuards } from '@/api/wg'
import { CreateWireGuardRequest, ListNetworksRequest, ListWireGuardsRequest } from '@/lib/pb/api_wg'
import { WireGuardConfig } from '@/lib/pb/types_wg'
import { cn } from '@/lib/utils'
import { wireGuardFormErrorKey } from '@/lib/wg-display'
import { ExternalDeviceConfView } from './external-device-conf'
import { filterAccessPointCandidates } from './access-point'

const cidrRe = /^(\d{1,3}\.){3}\d{1,3}\/\d{1,2}$/

// Curve25519 公私钥都是 44 字符的 base64 字符串,格式上无法区分;这里只做宽松的形态校验
// (长度 + 结尾 padding),真正的合法性由后端 wgtypes.ParseKey 把关(spec Task 2 审查结论)。
const looksLikeBase64Key = (v: string) => v.length === 44 && v.endsWith('=')

const externalFormSchema = z
  .object({
    displayName: z.string().trim().min(1).max(255),
    networkId: z.number().int().positive(),
    keyMode: z.enum(['panel', 'byok']).default('panel'),
    publicKey: z.string().default(''),
    accessPointWgId: z.number().int().positive(),
    advertisedRoutes: z.array(z.string().regex(cidrRe, 'wg.form.invalidCidr')).default([]),
  })
  .superRefine((values, ctx) => {
    if (values.keyMode === 'byok' && !looksLikeBase64Key(values.publicKey.trim())) {
      ctx.addIssue({ code: z.ZodIssueCode.custom, path: ['publicKey'], message: 'invalid public key' })
    }
  })

type ExternalFormValues = z.infer<typeof externalFormSchema>

const STEP_FIELDS: Record<number, (keyof ExternalFormValues)[]> = {
  0: ['displayName', 'networkId'],
  1: ['keyMode', 'publicKey'],
  2: ['accessPointWgId'],
  3: ['advertisedRoutes'],
}

const getErrorMessage = (err: unknown): string => {
  if (typeof err === 'string') return err
  if (err && typeof err === 'object' && 'message' in err && typeof (err as any).message === 'string') {
    return (err as any).message
  }
  return String(err)
}

const defaultValues = (externalNetworkId?: number): ExternalFormValues => ({
  displayName: '',
  networkId: externalNetworkId ?? 0,
  keyMode: 'panel',
  publicKey: '',
  accessPointWgId: 0,
  advertisedRoutes: [],
})

export interface ExternalDeviceWizardProps {
  networkId?: number
  open: boolean
  onOpenChange: (open: boolean) => void
  onDone?: () => void
}

// ExternalDeviceWizard 是受控组件(open/onOpenChange 由调用方管理),而非像 JoinNetworkWizard
// 那样自带 DialogTrigger——它是从 JoinNetworkWizard 的"外部设备"分支里程序化打开的,没有自己
// 独立的触发入口。networkId 未提供时(如全局 wireguards 列表页没有固定网络),Step 0 名称输入旁
// 会并排一个网络 Select,复用同一步骤而不是新增专门的"选网络"步骤(从简)。
export default function ExternalDeviceWizard({
  networkId: externalNetworkId,
  open,
  onOpenChange,
  onDone,
}: ExternalDeviceWizardProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [step, setStep] = useState(0)
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [createdId, setCreatedId] = useState<number | null>(null)

  const form = useForm<ExternalFormValues>({
    resolver: zodResolver(externalFormSchema),
    defaultValues: defaultValues(externalNetworkId),
  })

  const {
    mutate: submit,
    isPending,
    reset: resetSubmit,
  } = useMutation({
    mutationFn: async (values: ExternalFormValues) => {
      const effectiveNetworkId = externalNetworkId ?? values.networkId
      const res = await createWireGuard(
        CreateWireGuardRequest.create({
          wireguardConfig: WireGuardConfig.create({
            memberKind: 'external',
            displayName: values.displayName.trim(),
            interfaceName: '',
            localAddress: '',
            networkId: effectiveNetworkId,
            accessPointWgId: values.accessPointWgId,
            publicKey: values.keyMode === 'byok' ? values.publicKey.trim() : '',
            advertisedRoutes: values.advertisedRoutes,
          }),
        }),
      )
      // 直接消费 create 响应里的 wireguard_config.id,避免二次列表查询在并发创建时
      // 选中错误成员,导致完成页展示另一台设备的私钥/QR。
      const createdId = res.wireguardConfig?.id
      if (!createdId) throw new Error('created device not found')
      return createdId
    },
    onSuccess: (id) => {
      setCreatedId(id)
      queryClient.invalidateQueries({ queryKey: ['listWireGuards'] })
      toast.success(t('wg.externalDevice.success'))
      onDone?.()
    },
    onError: (err: unknown) => {
      const message = getErrorMessage(err)
      const key = wireGuardFormErrorKey(message)
      setSubmitError(key ? t(key) : message)
    },
  })

  useEffect(() => {
    if (open) {
      setStep(0)
      setSubmitError(null)
      setCreatedId(null)
      resetSubmit()
      form.reset(defaultValues(externalNetworkId))
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  const networkId = form.watch('networkId')
  const keyMode = form.watch('keyMode')

  const { data: networksData } = useQuery({
    queryKey: ['listNetworks', 'externalWizard'],
    queryFn: () => listNetworks(ListNetworksRequest.create({ page: 1, pageSize: 100 })),
    enabled: open && externalNetworkId === undefined,
  })
  const networks = networksData?.networks ?? []

  const { data: apData } = useQuery({
    queryKey: ['listWireGuards', 'externalWizardAccessPoint', networkId],
    queryFn: () => listWireGuards(ListWireGuardsRequest.create({ page: 1, pageSize: 200, networkId })),
    enabled: open && !!networkId,
  })
  // 过滤口径见 access-point.ts 的 filterAccessPointCandidates(Task 19 修正结论,
  // 与后端 services/wg/node_capability.go 的 transportNameOf 判定口径对齐)。
  const accessPoints = filterAccessPointCandidates(apData?.wireguardConfigs ?? [])

  const goNext = async () => {
    const fields = STEP_FIELDS[step]
    const valid = await form.trigger(fields)
    if (valid) setStep((s) => Math.min(4, s + 1))
  }
  const goBack = () => {
    setSubmitError(null)
    setStep((s) => Math.max(0, s - 1))
  }

  const onSubmitFinal = (values: ExternalFormValues) => {
    setSubmitError(null)
    setStep(4)
    submit(values)
  }

  const stepLabels = [
    t('wg.externalDevice.stepName'),
    t('wg.externalDevice.stepKeyMode'),
    t('wg.externalDevice.stepAccessPoint'),
    t('wg.externalDevice.stepRoutes'),
    t('wg.externalDevice.stepDone'),
  ]

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-[680px] max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{t('wg.externalDevice.title')}</DialogTitle>
        </DialogHeader>

        <div className="flex items-center gap-2 text-xs text-muted-foreground">
          {stepLabels.map((label, idx) => (
            <React.Fragment key={label}>
              {idx > 0 && <div className="h-px flex-1 bg-border" />}
              <div className={cn('flex items-center gap-1.5', idx === step && 'text-foreground font-medium')}>
                <span
                  className={cn(
                    'flex h-5 w-5 shrink-0 items-center justify-center rounded-full border text-[11px]',
                    idx === step ? 'border-primary bg-primary text-primary-foreground' : 'border-border',
                    idx < step && 'border-primary text-primary',
                  )}
                >
                  {idx + 1}
                </span>
                <span className="whitespace-nowrap">{label}</span>
              </div>
            </React.Fragment>
          ))}
        </div>

        <Form {...form}>
          <form onSubmit={form.handleSubmit(onSubmitFinal)} className="space-y-4">
            {step === 0 && (
              <div className="space-y-3">
                {externalNetworkId === undefined && (
                  <FormField
                    control={form.control}
                    name="networkId"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('wg.joinWizard.network')}</FormLabel>
                        <Select
                          value={field.value ? String(field.value) : ''}
                          onValueChange={(value) => field.onChange(Number(value))}
                        >
                          <FormControl>
                            <SelectTrigger>
                              <SelectValue placeholder={t('wg.joinWizard.network') as string} />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent>
                            {networks.map((n) => (
                              <SelectItem key={n.id} value={String(n.id)}>
                                {n.name}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                )}

                <FormField
                  control={form.control}
                  name="displayName"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('wg.externalDevice.name')}</FormLabel>
                      <FormControl>
                        <Input {...field} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>
            )}

            {step === 1 && (
              <div className="space-y-3">
                <FormField
                  control={form.control}
                  name="keyMode"
                  render={({ field }) => (
                    <FormItem>
                      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                        <Card
                          role="button"
                          onClick={() => field.onChange('panel')}
                          className={cn(
                            'cursor-pointer transition-colors hover:border-primary',
                            field.value === 'panel' && 'border-primary ring-1 ring-primary',
                          )}
                        >
                          <CardHeader>
                            <Wand2 className="h-6 w-6 text-muted-foreground" />
                            <CardTitle className="text-base">{t('wg.externalDevice.keyModePanel')}</CardTitle>
                            <CardDescription>{t('wg.externalDevice.keyModePanelDesc')}</CardDescription>
                          </CardHeader>
                        </Card>
                        <Card
                          role="button"
                          onClick={() => field.onChange('byok')}
                          className={cn(
                            'cursor-pointer transition-colors hover:border-primary',
                            field.value === 'byok' && 'border-primary ring-1 ring-primary',
                          )}
                        >
                          <CardHeader>
                            <KeyRound className="h-6 w-6 text-muted-foreground" />
                            <CardTitle className="text-base">{t('wg.externalDevice.keyModeByok')}</CardTitle>
                            <CardDescription>{t('wg.externalDevice.keyModeByokDesc')}</CardDescription>
                          </CardHeader>
                        </Card>
                      </div>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                {keyMode === 'byok' && (
                  <FormField
                    control={form.control}
                    name="publicKey"
                    render={({ field, fieldState }) => (
                      <FormItem>
                        <FormLabel>{t('wg.externalDevice.publicKey')}</FormLabel>
                        <FormControl>
                          <Input {...field} placeholder="xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx=" />
                        </FormControl>
                        {fieldState.invalid && (
                          <p className="text-[0.8rem] font-medium text-destructive">
                            {t('wg.externalDevice.publicKeyInvalid')}
                          </p>
                        )}
                      </FormItem>
                    )}
                  />
                )}
              </div>
            )}

            {step === 2 && (
              <div className="space-y-3">
                <FormField
                  control={form.control}
                  name="accessPointWgId"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('wg.externalDevice.accessPoint')}</FormLabel>
                      {accessPoints.length === 0 ? (
                        <Alert>
                          <AlertDescription>{t('wg.externalDevice.noAccessPoint')}</AlertDescription>
                        </Alert>
                      ) : (
                        <Select
                          value={field.value ? String(field.value) : ''}
                          onValueChange={(value) => field.onChange(Number(value))}
                        >
                          <FormControl>
                            <SelectTrigger>
                              <SelectValue placeholder={t('wg.externalDevice.accessPoint') as string} />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent>
                            {accessPoints.map((w) => (
                              <SelectItem key={w.id} value={String(w.id)}>
                                {w.displayName} ({w.localAddress})
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      )}
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>
            )}

            {step === 3 && (
              <div className="space-y-3">
                <FormField
                  control={form.control}
                  name="advertisedRoutes"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('wg.externalDevice.routes')}</FormLabel>
                      <FormControl>
                        <StringListInput value={field.value} onChange={field.onChange} />
                      </FormControl>
                      <p className="text-[0.8rem] text-muted-foreground">
                        {t('wg.joinWizard.advertisedRoutesHint')}
                      </p>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>
            )}

            {step === 4 && (
              <div className="space-y-3 py-2">
                {isPending && (
                  <div className="flex items-center justify-center gap-2 py-8 text-sm text-muted-foreground">
                    <Loader2 className="h-4 w-4 animate-spin" />
                    {t('common.loading')}
                  </div>
                )}
                {!isPending && submitError && (
                  <Alert variant="destructive">
                    <AlertDescription>{submitError}</AlertDescription>
                  </Alert>
                )}
                {!isPending && !submitError && createdId != null && <ExternalDeviceConfView wireguardId={createdId} />}
              </div>
            )}

            {submitError && step < 4 && (
              <Alert variant="destructive">
                <AlertDescription>{submitError}</AlertDescription>
              </Alert>
            )}

            <DialogFooter>
              {step > 0 && step < 4 && (
                <Button type="button" variant="outline" onClick={goBack} disabled={isPending}>
                  {t('wg.joinWizard.back')}
                </Button>
              )}
              {step === 4 && submitError && !isPending && (
                <Button type="button" variant="outline" onClick={goBack}>
                  {t('wg.joinWizard.back')}
                </Button>
              )}
              {step < 3 && (
                <Button type="button" onClick={goNext}>
                  {t('wg.joinWizard.next')}
                </Button>
              )}
              {step === 3 && (
                <Button type="submit" disabled={isPending}>
                  {isPending && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                  {t('wg.joinWizard.submit')}
                </Button>
              )}
              {step === 4 && !isPending && !submitError && (
                <Button type="button" onClick={() => onOpenChange(false)}>
                  {t('wg.externalDevice.close')}
                </Button>
              )}
            </DialogFooter>
          </form>
        </Form>
      </DialogContent>
    </Dialog>
  )
}
