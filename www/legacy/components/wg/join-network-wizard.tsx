'use client'

import React, { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { ChevronDown, Laptop, Router } from 'lucide-react'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
  DialogFooter,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Card, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'
import { Switch } from '@/components/ui/switch'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Form, FormField, FormItem, FormLabel, FormControl, FormMessage } from '@/components/ui/form'
import { ClientSelector } from '@/components/base/client-selector'
import StringListInput from '@/components/base/list-input'
import { listEndpoints, listNetworks, createWireGuard } from '@/api/wg'
import {
  CreateWireGuardRequest,
  ListEndpointsRequest,
  ListNetworksRequest,
} from '@/lib/pb/api_wg'
import { WireGuardConfig } from '@/lib/pb/types_wg'
import {
  createLocalAddress,
  isValidIPv4OrCIDR,
  nextDefaultDisplayName,
  wireGuardFormErrorKey,
} from '@/lib/wg-display'
import { cn } from '@/lib/utils'

const cidrRe = /^(\d{1,3}\.){3}\d{1,3}\/\d{1,2}$/

const joinFormSchema = z
  .object({
    displayName: z.string().trim().max(255).default(''),
    clientId: z.string().min(1),
    networkId: z.number().int().positive(),
    addressMode: z.enum(['auto', 'manual']).default('auto'),
    localAddr: z.string().default(''),
    endpointIds: z.array(z.number()).default([]),
    backendType: z.enum(['embedded', 'kernel']).default('embedded'),
    ifName: z.string().min(1).default('frpp0'),
    mtu: z.number().int().min(1280).max(1500).default(1420),
    listenPort: z.number().int().min(0).max(65535).default(51820),
    tags: z.array(z.string()).default([]),
    advertisedRoutes: z.array(z.string().regex(cidrRe, 'wg.form.invalidCidr')).default([]),
    masquerade: z.boolean().default(false),
  })
  .superRefine((values, ctx) => {
    if (values.addressMode === 'manual' && !isValidIPv4OrCIDR(values.localAddr.trim())) {
      ctx.addIssue({ code: z.ZodIssueCode.custom, path: ['localAddr'], message: 'wg.form.invalidIp' })
    }
  })

type JoinFormValues = z.infer<typeof joinFormSchema>

const STEP_FIELDS: Record<number, (keyof JoinFormValues)[]> = {
  1: ['displayName', 'clientId', 'networkId', 'addressMode', 'localAddr'],
  2: ['endpointIds', 'backendType'],
  3: ['ifName', 'mtu', 'listenPort', 'tags', 'advertisedRoutes', 'masquerade'],
}

const getErrorMessage = (err: unknown): string => {
  if (typeof err === 'string') return err
  if (err && typeof err === 'object' && 'message' in err && typeof (err as any).message === 'string') {
    return (err as any).message
  }
  return String(err)
}

const defaultValues = (externalClientId?: string, externalNetworkId?: number, initIfName?: string): JoinFormValues => ({
  displayName: externalClientId ?? '',
  clientId: externalClientId ?? '',
  networkId: externalNetworkId ?? 0,
  addressMode: 'auto',
  localAddr: '',
  endpointIds: [],
  backendType: 'embedded',
  ifName: initIfName ?? 'frpp0',
  mtu: 1420,
  listenPort: 51820,
  tags: [],
  advertisedRoutes: [],
  masquerade: false,
})

export interface JoinNetworkWizardProps {
  clientId?: string
  networkId?: number
  children: React.ReactNode
  onJoined?: () => void
  onSelectExternal?: () => void
  initIfName?: string
}

export default function JoinNetworkWizard({
  clientId: externalClientId,
  networkId: externalNetworkId,
  children,
  onJoined,
  onSelectExternal,
  initIfName,
}: JoinNetworkWizardProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const [step, setStep] = useState(0)
  const [submitError, setSubmitError] = useState<string | null>(null)

  const form = useForm<JoinFormValues>({
    resolver: zodResolver(joinFormSchema),
    defaultValues: defaultValues(externalClientId, externalNetworkId, initIfName),
  })

  useEffect(() => {
    if (open) {
      setStep(0)
      setSubmitError(null)
      form.reset(defaultValues(externalClientId, externalNetworkId, initIfName))
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  const clientId = form.watch('clientId')
  const addressMode = form.watch('addressMode')
  const backendType = form.watch('backendType')

  const { data: networksData } = useQuery({
    queryKey: ['listNetworks', 'joinWizard'],
    queryFn: () => listNetworks(ListNetworksRequest.create({ page: 1, pageSize: 100 })),
    enabled: open,
  })
  const networks = networksData?.networks ?? []

  const { data: endpointsData } = useQuery({
    queryKey: ['listEndpoints', 'joinWizard', clientId],
    queryFn: () => listEndpoints(ListEndpointsRequest.create({ page: 1, pageSize: 100, clientId })),
    enabled: open && !!clientId,
  })
  const endpoints = endpointsData?.endpoints ?? []

  const { mutate: submit, isPending } = useMutation({
    mutationFn: (values: JoinFormValues) =>
      createWireGuard(
        CreateWireGuardRequest.create({
          wireguardConfig: WireGuardConfig.create({
            clientId: values.clientId,
            networkId: values.networkId,
            displayName: values.displayName.trim(),
            interfaceName: values.ifName,
            localAddress: createLocalAddress(values.addressMode, values.localAddr),
            listenPort: values.listenPort,
            interfaceMtu: values.mtu,
            advertisedEndpoints: endpoints.filter((e) => values.endpointIds.includes(e.id)),
            tags: values.tags,
            backendType: values.backendType,
            memberKind: 'managed',
            advertisedRoutes: values.advertisedRoutes,
            advertisedRoutesMasquerade: values.masquerade,
          }),
        }),
      ),
    onSuccess: () => {
      toast.success(t('wg.joinWizard.success'))
      queryClient.invalidateQueries({ queryKey: ['listWireGuards'] })
      onJoined?.()
      setOpen(false)
    },
    onError: (err: unknown) => {
      const message = getErrorMessage(err)
      const key = wireGuardFormErrorKey(message)
      setSubmitError(key ? t(key) : message)
    },
  })

  const goNext = async () => {
    const fields = STEP_FIELDS[step]
    const valid = await form.trigger(fields)
    if (valid) setStep((s) => Math.min(3, s + 1))
  }
  const goBack = () => {
    setSubmitError(null)
    setStep((s) => Math.max(0, s - 1))
  }

  const onSubmit = (values: JoinFormValues) => {
    setSubmitError(null)
    submit(values)
  }

  const handleClientChange = (nextClientID: string) => {
    const displayNameDirty = form.getFieldState('displayName').isDirty
    form.setValue('clientId', nextClientID, { shouldDirty: true, shouldValidate: true })
    form.setValue(
      'displayName',
      nextDefaultDisplayName(form.getValues('displayName'), displayNameDirty, nextClientID),
      { shouldDirty: displayNameDirty, shouldValidate: true },
    )
  }

  const selectManaged = () => setStep(1)
  const selectExternal = () => {
    setOpen(false)
    onSelectExternal?.()
  }

  const stepLabels = [
    t('wg.joinWizard.stepType'),
    t('wg.joinWizard.stepNetwork'),
    t('wg.joinWizard.stepAccess'),
    t('wg.joinWizard.stepAdvanced'),
  ]

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>{children}</DialogTrigger>
      <DialogContent className="sm:max-w-[600px]">
        <DialogHeader>
          <DialogTitle>{t('wg.joinWizard.title')}</DialogTitle>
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

        {step === 0 && (
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 py-2">
            <Card
              className="cursor-pointer transition-colors hover:border-primary"
              onClick={selectManaged}
              role="button"
            >
              <CardHeader>
                <Laptop className="h-6 w-6 text-muted-foreground" />
                <CardTitle className="text-base">{t('wg.joinWizard.typeManaged')}</CardTitle>
                <CardDescription>{t('wg.joinWizard.typeManagedDesc')}</CardDescription>
              </CardHeader>
            </Card>
            <Card
              className="cursor-pointer transition-colors hover:border-primary"
              onClick={selectExternal}
              role="button"
            >
              <CardHeader>
                <Router className="h-6 w-6 text-muted-foreground" />
                <CardTitle className="text-base">{t('wg.joinWizard.typeExternal')}</CardTitle>
                <CardDescription>{t('wg.joinWizard.typeExternalDesc')}</CardDescription>
              </CardHeader>
            </Card>
          </div>
        )}

        {step > 0 && (
          <Form {...form}>
            <form onSubmit={form.handleSubmit(onSubmit)} className="space-y-4">
              {step === 1 && (
                <div className="space-y-3">
                  <FormField
                    control={form.control}
                    name="displayName"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('wg.joinWizard.displayName')}</FormLabel>
                        <FormControl>
                          <Input {...field} />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <div className="space-y-2">
                    <Label>{t('wg.joinWizard.client')}</Label>
                    {externalClientId ? (
                      <Input value={externalClientId} disabled className="text-sm" />
                    ) : (
                      <FormField
                        control={form.control}
                        name="clientId"
                        render={({ field }) => (
                          <FormItem>
                            <FormControl>
                              <ClientSelector clientID={field.value} setClientID={handleClientChange} />
                            </FormControl>
                            <FormMessage />
                          </FormItem>
                        )}
                      />
                    )}
                  </div>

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

                  <FormField
                    control={form.control}
                    name="addressMode"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('wg.joinWizard.addressMode')}</FormLabel>
                        <FormControl>
                          <Tabs value={field.value} onValueChange={field.onChange}>
                            <TabsList className="grid w-full grid-cols-2">
                              <TabsTrigger value="auto">{t('wg.joinWizard.addressAuto')}</TabsTrigger>
                              <TabsTrigger value="manual">{t('wg.joinWizard.addressManual')}</TabsTrigger>
                            </TabsList>
                          </Tabs>
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  {addressMode === 'manual' && (
                    <FormField
                      control={form.control}
                      name="localAddr"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t('wg.joinWizard.address')}</FormLabel>
                          <FormControl>
                            <Input {...field} />
                          </FormControl>
                          <FormMessage />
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
                    name="endpointIds"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('wg.joinWizard.endpoint')}</FormLabel>
                        <FormControl>
                          <div className="max-h-40 space-y-2 overflow-auto rounded border p-2">
                            {endpoints.map((e) => (
                              <Label key={e.id} className="flex items-center gap-2 text-sm">
                                <Checkbox
                                  checked={field.value.includes(e.id)}
                                  onCheckedChange={(checked) => {
                                    const next = !!checked
                                      ? [...field.value, e.id]
                                      : field.value.filter((id) => id !== e.id)
                                    field.onChange(next)
                                  }}
                                />
                                <span>
                                  {e.host}:{e.port}
                                </span>
                              </Label>
                            ))}
                            {endpoints.length === 0 && (
                              <div className="text-sm text-muted-foreground">{t('table.noData')}</div>
                            )}
                          </div>
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name="backendType"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('wg.joinWizard.backendType')}</FormLabel>
                        <Select value={field.value} onValueChange={field.onChange}>
                          <FormControl>
                            <SelectTrigger>
                              <SelectValue />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent>
                            <SelectItem value="embedded">embedded</SelectItem>
                            <SelectItem value="kernel">kernel</SelectItem>
                          </SelectContent>
                        </Select>
                        {backendType === 'kernel' && (
                          <p className="text-[0.8rem] text-muted-foreground">{t('wg.joinWizard.kernelHint')}</p>
                        )}
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>
              )}

              {step === 3 && (
                <div className="space-y-3">
                  <Collapsible defaultOpen={false}>
                    <CollapsibleTrigger asChild>
                      <Button variant="ghost" size="sm" type="button" className="flex items-center gap-1 px-0">
                        <ChevronDown className="h-4 w-4" />
                        {t('wg.joinWizard.stepAdvanced')}
                      </Button>
                    </CollapsibleTrigger>
                    <CollapsibleContent className="space-y-3 pt-2">
                      <div className="grid grid-cols-2 gap-2">
                        <FormField
                          control={form.control}
                          name="ifName"
                          render={({ field }) => (
                            <FormItem>
                              <FormLabel>{t('wg.joinWizard.ifName')}</FormLabel>
                              <FormControl>
                                <Input {...field} />
                              </FormControl>
                              <FormMessage />
                            </FormItem>
                          )}
                        />
                        <FormField
                          control={form.control}
                          name="mtu"
                          render={({ field }) => (
                            <FormItem>
                              <FormLabel>{t('wg.joinWizard.mtu')}</FormLabel>
                              <FormControl>
                                <Input
                                  type="number"
                                  value={field.value}
                                  onChange={(e) => field.onChange(Number(e.target.value) || 0)}
                                />
                              </FormControl>
                              <FormMessage />
                            </FormItem>
                          )}
                        />
                      </div>

                      <FormField
                        control={form.control}
                        name="listenPort"
                        render={({ field }) => (
                          <FormItem>
                            <FormLabel>{t('wg.joinWizard.listenPort')}</FormLabel>
                            <FormControl>
                              <Input
                                type="number"
                                value={field.value}
                                onChange={(e) => field.onChange(Number(e.target.value) || 0)}
                              />
                            </FormControl>
                            <FormMessage />
                          </FormItem>
                        )}
                      />

                      <FormField
                        control={form.control}
                        name="tags"
                        render={({ field }) => (
                          <FormItem>
                            <FormLabel>{t('wg.joinWizard.tags')}</FormLabel>
                            <FormControl>
                              <StringListInput value={field.value} onChange={field.onChange} />
                            </FormControl>
                            <FormMessage />
                          </FormItem>
                        )}
                      />

                      <FormField
                        control={form.control}
                        name="advertisedRoutes"
                        render={({ field }) => (
                          <FormItem>
                            <FormLabel>{t('wg.joinWizard.advertisedRoutes')}</FormLabel>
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

                      <FormField
                        control={form.control}
                        name="masquerade"
                        render={({ field }) => (
                          <FormItem className="flex flex-row items-center justify-between rounded border p-2">
                            <div className="space-y-0.5">
                              <FormLabel>{t('wg.joinWizard.masquerade')}</FormLabel>
                              <p className="text-[0.8rem] text-muted-foreground">
                                {t('wg.joinWizard.masqueradeHint')}
                              </p>
                            </div>
                            <FormControl>
                              <Switch checked={field.value} onCheckedChange={field.onChange} />
                            </FormControl>
                          </FormItem>
                        )}
                      />
                    </CollapsibleContent>
                  </Collapsible>
                </div>
              )}

              {submitError && (
                <Alert variant="destructive">
                  <AlertDescription>{submitError}</AlertDescription>
                </Alert>
              )}

              <DialogFooter>
                {step > 0 && (
                  <Button type="button" variant="outline" onClick={goBack} disabled={isPending}>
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
                    {t('wg.joinWizard.submit')}
                  </Button>
                )}
              </DialogFooter>
            </form>
          </Form>
        )}
      </DialogContent>
    </Dialog>
  )
}
