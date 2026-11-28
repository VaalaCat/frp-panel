"use client"

import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useQuery } from '@tanstack/react-query'
import { ChevronDown, Eye, EyeOff } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Checkbox } from '@/components/ui/checkbox'
import { Switch } from '@/components/ui/switch'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Form, FormField, FormItem, FormLabel, FormControl, FormMessage } from '@/components/ui/form'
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
import StringListInput from '../base/list-input'
import { getNetwork, listEndpoints, updateWireGuard } from '@/api/wg'
import { GetNetworkRequest, ListEndpointsRequest, UpdateWireGuardRequest } from '@/lib/pb/api_wg'
import { Endpoint, WireGuardConfig } from '@/lib/pb/types_wg'
import { buildWireGuardEditConfig, isValidIPv4OrCIDR, wireGuardFormErrorKey } from '@/lib/wg-display'

const cidrRe = /^(\d{1,3}\.){3}\d{1,3}\/\d{1,2}$/

// 与后端 configNeedsRecreate 对齐(services/wg/wgctrl_runtime.go:125-138)——改这些字段会
// 重建接口、连接瞬断。ifName 不在此列:本表单把接口名设为编辑态只读,改名走"删除后重建"。
const RECREATE_FIELDS = [
	'privateKey',
	'localAddr',
	'listenPort',
	'wsListenPort',
	'mtu',
	'useGvisorNet',
	'backendType',
	'advertisedRoutes',
	'advertisedRoutesMasquerade',
] as const

function ipToInt(ip: string): number | null {
	const parts = ip.split('.')
	if (parts.length !== 4) return null
	const nums = parts.map((p) => Number(p))
	if (nums.some((n) => !Number.isInteger(n) || n < 0 || n > 255)) return null
	return ((nums[0] << 24) | (nums[1] << 16) | (nums[2] << 8) | nums[3]) >>> 0
}

// 判断 IPv4 地址(可带 /mask 后缀)是否落在给定 CIDR 网段内。仅做前端粗校验、给出即时反馈,
// 权威校验以后端为准;任一侧解析失败时放行,交由后端兜底。
function isIpInCidr(ip: string, cidr: string): boolean {
	const addr = ip.split('/')[0]
	const [netAddr, maskStr] = cidr.split('/')
	const mask = Number(maskStr)
	if (!netAddr || !Number.isInteger(mask) || mask < 0 || mask > 32) return true
	const addrInt = ipToInt(addr)
	const netInt = ipToInt(netAddr)
	if (addrInt === null || netInt === null) return true
	const maskBits = mask === 0 ? 0 : (~0 << (32 - mask)) >>> 0
	return (addrInt & maskBits) === (netInt & maskBits)
}

function buildSchema(networkCidrRef: React.MutableRefObject<string>, memberKind: string, clientID: string) {
	return z.object({
		// 基础
		displayName: z.string().trim().max(255),
		ifName: z.string(),
		localAddr: z.string(),
		// 连接
		listenPort: z.number().int().min(0).max(65535),
		wsListenPort: z.number().int().min(0).max(65535),
		backendType: z.enum(['embedded', 'kernel']),
		endpointIds: z.array(z.number()).default([]),
		privateKey: z.string(),
		// 高级
		mtu: z.number().int().min(1280).max(1500),
		dnsServers: z.array(z.string().ip()).default([]),
		useGvisorNet: z.boolean(),
		tags: z.array(z.string()).default([]),
		advertisedRoutes: z.array(z.string().regex(cidrRe, 'wg.form.invalidCidr')).default([]),
		advertisedRoutesMasquerade: z.boolean().default(false),
	}).superRefine((values, ctx) => {
		if (memberKind === 'external') {
			if (values.displayName.length === 0) {
				ctx.addIssue({ code: z.ZodIssueCode.custom, path: ['displayName'], message: 'wg.joinWizard.displayName' })
			}
			return
		}
		if (!clientID.trim()) {
			ctx.addIssue({ code: z.ZodIssueCode.custom, path: ['ifName'], message: 'wg.joinWizard.client' })
		}
		if (!values.ifName.trim()) {
			ctx.addIssue({ code: z.ZodIssueCode.custom, path: ['ifName'], message: 'wg.wireguardForm.interfaceName' })
		}
		if (!isValidIPv4OrCIDR(values.localAddr.trim())) {
			ctx.addIssue({ code: z.ZodIssueCode.custom, path: ['localAddr'], message: 'wg.form.invalidIp' })
		} else if (networkCidrRef.current && !isIpInCidr(values.localAddr.trim(), networkCidrRef.current)) {
			ctx.addIssue({ code: z.ZodIssueCode.custom, path: ['localAddr'], message: 'wg.form.localAddrNotInCidr' })
		}
		if (!values.privateKey.trim()) {
			ctx.addIssue({ code: z.ZodIssueCode.custom, path: ['privateKey'], message: 'wg.wireguardForm.privateKey' })
		}
	})
}

type WireGuardFormValues = z.infer<ReturnType<typeof buildSchema>>
type RecreateField = (typeof RECREATE_FIELDS)[number]

// 重建提示中字段的展示名——复用 wg.wireguardForm.*(本表单原有 key)或新增的 wg.form.*。
const RECREATE_FIELD_LABEL_KEYS: Record<RecreateField, string> = {
	privateKey: 'wg.wireguardForm.privateKey',
	localAddr: 'wg.wireguardForm.localAddress',
	listenPort: 'wg.wireguardForm.port',
	wsListenPort: 'wg.wireguardForm.wsListenPort',
	mtu: 'wg.wireguardForm.mtu',
	useGvisorNet: 'wg.wireguardForm.useGvisorNet',
	backendType: 'wg.form.backendType',
	advertisedRoutes: 'wg.form.advertisedRoutes',
	advertisedRoutesMasquerade: 'wg.form.masquerade',
}

const toFormValues = (wg: WireGuardConfig): WireGuardFormValues => ({
	displayName: wg.displayName ?? '',
	ifName: wg.interfaceName ?? '',
	localAddr: wg.localAddress ?? '',
	listenPort: wg.listenPort ?? 51820,
	wsListenPort: wg.wsListenPort ?? 0,
	backendType: wg.backendType === 'kernel' ? 'kernel' : 'embedded',
	endpointIds: (wg.advertisedEndpoints ?? []).map((e) => e.id || 0).filter((id) => id > 0),
	privateKey: wg.privateKey ?? '',
	mtu: wg.interfaceMtu ?? 1420,
	dnsServers: wg.dnsServers ?? [],
	useGvisorNet: wg.useGvisorNet ?? false,
	tags: wg.tags ?? [],
	advertisedRoutes: wg.advertisedRoutes ?? [],
	advertisedRoutesMasquerade: wg.advertisedRoutesMasquerade ?? false,
})

export default function WireGuardForm({
	clientId,
	wg,
	onSuccess,
	submitText,
}: {
	clientId: string
	wg: WireGuardConfig
	onSuccess?: () => void
	submitText?: string
}) {
	const { t } = useTranslation()
	const [loading, setLoading] = useState(false)
	const [showPrivateKey, setShowPrivateKey] = useState(false)
	const [confirmOpen, setConfirmOpen] = useState(false)
	const [pendingValues, setPendingValues] = useState<WireGuardFormValues | null>(null)
	const [recreateFields, setRecreateFields] = useState<RecreateField[]>([])
	const networkCidrRef = useRef('')
	const isManaged = wg.memberKind !== 'external'

	const schema = useMemo(() => buildSchema(networkCidrRef, wg.memberKind, clientId), [wg.memberKind, clientId])

	const form = useForm<WireGuardFormValues>({
		resolver: zodResolver(schema),
		defaultValues: toFormValues(wg),
	})

	// 外部传入的 wg 变更时，刷新表单并丢弃上一成员尚未确认的重建请求。
	useEffect(() => {
		form.reset(toFormValues(wg))
		setConfirmOpen(false)
		setPendingValues(null)
		setRecreateFields([])
		// eslint-disable-next-line react-hooks/exhaustive-deps
	}, [wg])

	const backendType = form.watch('backendType')

	const { data: endpointsData } = useQuery({
		queryKey: ['listEndpoints', 'wireguardForm', clientId],
		queryFn: () => listEndpoints(ListEndpointsRequest.create({ page: 1, pageSize: 200, clientId })),
		enabled: isManaged && !!clientId,
	})
	const endpoints = useMemo(
		() => (endpointsData?.endpoints ?? []).map((e) => Endpoint.create({ id: e.id, host: e.host, port: e.port, clientId })),
		[endpointsData, clientId],
	)

	// localAddr 的网段归属校验用——从所属网络查询 CIDR，最终以后端校验为准
	const { data: networkData } = useQuery({
		queryKey: ['getNetwork', 'wireguardForm', wg.networkId],
		queryFn: () => getNetwork(GetNetworkRequest.create({ id: wg.networkId })),
		enabled: isManaged && !!wg.networkId,
	})
	useEffect(() => {
		networkCidrRef.current = networkData?.network?.cidr ?? ''
	}, [networkData])

	const doSubmit = async (values: WireGuardFormValues) => {
		if (!wg.id) return
		setLoading(true)
		try {
			const selected = endpoints.filter((e) => values.endpointIds.includes(e.id || 0))
			const config = buildWireGuardEditConfig(
				{ id: wg.id, networkId: wg.networkId, memberKind: wg.memberKind },
				clientId,
				values,
				selected,
			)
			await updateWireGuard(
				UpdateWireGuardRequest.create({
					wireguardConfig: WireGuardConfig.create(config),
				}),
			)
			toast.success(t('wg.form.saved'))
			onSuccess?.()
		} catch (e: unknown) {
			const message = e instanceof Error ? e.message : String(e)
			const key = wireGuardFormErrorKey(message)
			toast.error(key ? t(key) : message)
		} finally {
			setLoading(false)
			setPendingValues(null)
		}
	}

	const onValidSubmit = (values: WireGuardFormValues) => {
		const dirty = Object.keys(form.formState.dirtyFields) as (keyof WireGuardFormValues)[]
		const hits = isManaged
			? dirty.filter((f): f is RecreateField => (RECREATE_FIELDS as readonly string[]).includes(f))
			: []
		if (hits.length > 0) {
			setRecreateFields(hits)
			setPendingValues(values)
			setConfirmOpen(true)
			return
		}
		doSubmit(values)
	}

	const confirmRecreate = () => {
		setConfirmOpen(false)
		if (pendingValues) doSubmit(pendingValues)
	}

	return (
		<Form {...form}>
			<form onSubmit={form.handleSubmit(onValidSubmit)} className="space-y-4">
				<Card>
					<CardHeader className="pb-2">
						<CardTitle className="text-sm">{t('wg.form.groupBasic')}</CardTitle>
					</CardHeader>
					<CardContent className="space-y-3">
						<FormField
							control={form.control}
							name="displayName"
							render={({ field }) => (
								<FormItem>
									<FormLabel>{t('wg.display.displayName')}</FormLabel>
									<FormControl>
										<Input {...field} />
									</FormControl>
									<FormMessage />
								</FormItem>
							)}
						/>
						{isManaged && (
							<>
								<FormField
									control={form.control}
									name="ifName"
									render={({ field }) => (
										<FormItem>
											<FormLabel>{t('wg.wireguardForm.interfaceName')}</FormLabel>
											<FormControl>
												<Input {...field} disabled />
											</FormControl>
											<p className="text-[0.8rem] text-muted-foreground">{t('wg.form.ifNameReadonlyHint')}</p>
										</FormItem>
									)}
								/>
								<FormField
									control={form.control}
									name="localAddr"
									render={({ field }) => (
										<FormItem>
											<FormLabel>{t('wg.wireguardForm.localAddress')}</FormLabel>
											<FormControl>
												<Input {...field} />
											</FormControl>
											<FormMessage />
										</FormItem>
									)}
								/>
							</>
						)}
					</CardContent>
				</Card>

				{isManaged && <Card>
					<CardHeader className="pb-2">
						<CardTitle className="text-sm">{t('wg.form.groupConnection')}</CardTitle>
					</CardHeader>
					<CardContent className="space-y-3">
						<div className="grid grid-cols-2 gap-2">
							<FormField
								control={form.control}
								name="listenPort"
								render={({ field }) => (
									<FormItem>
										<FormLabel>{t('wg.wireguardForm.port')}</FormLabel>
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
								name="wsListenPort"
								render={({ field }) => (
									<FormItem>
										<FormLabel>{t('wg.wireguardForm.wsListenPort')}</FormLabel>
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
							name="backendType"
							render={({ field }) => (
								<FormItem>
									<FormLabel>{t('wg.form.backendType')}</FormLabel>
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
									{field.value === 'kernel' && (
										<p className="text-[0.8rem] text-muted-foreground">{t('wg.form.kernelHint')}</p>
									)}
									<FormMessage />
								</FormItem>
							)}
						/>

						<FormField
							control={form.control}
							name="privateKey"
							render={({ field }) => (
								<FormItem>
									<FormLabel>{t('wg.wireguardForm.privateKey')}</FormLabel>
									<FormControl>
										<div className="relative">
											<Input
												{...field}
												type={showPrivateKey ? 'text' : 'password'}
												placeholder="base64 private key"
												className="pr-9"
											/>
											<button
												type="button"
												className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground"
												onClick={() => setShowPrivateKey((v) => !v)}
											>
												{showPrivateKey ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
											</button>
										</div>
									</FormControl>
									<FormMessage />
								</FormItem>
							)}
						/>

						<FormField
							control={form.control}
							name="endpointIds"
							render={({ field }) => (
								<FormItem>
									<FormLabel>{t('wg.wireguardForm.selectEndpoint')}</FormLabel>
									<FormControl>
										<div className="max-h-40 space-y-2 overflow-auto rounded border p-2">
											{endpoints.map((e) => (
												<Label key={e.id} className="flex items-center gap-2 text-sm">
													<Checkbox
														checked={field.value.includes(e.id || 0)}
														onCheckedChange={(checked) => {
															const next = !!checked
																? [...field.value, e.id || 0]
																: field.value.filter((id) => id !== (e.id || 0))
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
					</CardContent>
				</Card>}

				<Card>
					<Collapsible defaultOpen={false}>
						<CardHeader className="pb-2">
							<CollapsibleTrigger asChild>
								<Button variant="ghost" size="sm" type="button" className="flex items-center gap-1 px-0 h-auto">
									<ChevronDown className="h-4 w-4" />
									<CardTitle className="text-sm">{t('wg.form.groupAdvanced')}</CardTitle>
								</Button>
							</CollapsibleTrigger>
						</CardHeader>
						<CollapsibleContent>
							<CardContent className="space-y-3">
									{isManaged && (
										<>
											<FormField
												control={form.control}
												name="mtu"
												render={({ field }) => (
													<FormItem>
														<FormLabel>{t('wg.wireguardForm.mtu')}</FormLabel>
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
												name="dnsServers"
												render={({ field }) => (
													<FormItem>
														<FormLabel>{t('wg.form.dnsServers')}</FormLabel>
														<FormControl>
															<StringListInput value={field.value} onChange={field.onChange} />
														</FormControl>
														<FormMessage />
													</FormItem>
												)}
											/>

											<FormField
												control={form.control}
												name="useGvisorNet"
												render={({ field }) => (
													<FormItem className="flex flex-row items-center justify-between rounded border p-2">
														<div className="space-y-0.5">
															<FormLabel>{t('wg.wireguardForm.useGvisorNet')}</FormLabel>
															{backendType === 'kernel' && (
																<p className="text-[0.8rem] text-muted-foreground">{t('wg.form.gvisorKernelConflict')}</p>
															)}
														</div>
														<FormControl>
															<Switch
																checked={field.value}
																onCheckedChange={field.onChange}
																disabled={backendType === 'kernel'}
															/>
														</FormControl>
													</FormItem>
												)}
											/>
										</>
									)}

								<FormField
									control={form.control}
									name="tags"
									render={({ field }) => (
										<FormItem>
											<FormLabel>{t('wg.wireguardForm.tags')}</FormLabel>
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
											<FormLabel>{t('wg.form.advertisedRoutes')}</FormLabel>
											<FormControl>
												<StringListInput value={field.value} onChange={field.onChange} />
											</FormControl>
											<p className="text-[0.8rem] text-muted-foreground">{t('wg.form.advertisedRoutesHint')}</p>
											<FormMessage />
										</FormItem>
									)}
								/>

								<FormField
									control={form.control}
									name="advertisedRoutesMasquerade"
									render={({ field }) => (
										<FormItem className="flex flex-row items-center justify-between rounded border p-2">
											<div className="space-y-0.5">
												<FormLabel>{t('wg.form.masquerade')}</FormLabel>
												<p className="text-[0.8rem] text-muted-foreground">{t('wg.form.masqueradeHint')}</p>
											</div>
											<FormControl>
												<Switch checked={field.value} onCheckedChange={field.onChange} />
											</FormControl>
										</FormItem>
									)}
								/>
							</CardContent>
						</CollapsibleContent>
					</Collapsible>
				</Card>

				<div className="flex justify-end gap-2 pt-2">
					<Button type="submit" disabled={loading}>
						{submitText ?? t('wg.wireguardForm.submit')}
					</Button>
				</div>
			</form>

			<AlertDialog open={confirmOpen} onOpenChange={setConfirmOpen}>
				<AlertDialogContent>
					<AlertDialogHeader>
						<AlertDialogTitle>{t('wg.form.recreateWarningTitle')}</AlertDialogTitle>
						<AlertDialogDescription>
							{t('wg.form.recreateWarning', {
								fields: recreateFields.map((f) => t(RECREATE_FIELD_LABEL_KEYS[f])).join(', '),
							})}
						</AlertDialogDescription>
					</AlertDialogHeader>
					<AlertDialogFooter>
						<AlertDialogCancel>{t('wg.common.cancel')}</AlertDialogCancel>
						<AlertDialogAction onClick={confirmRecreate}>{t('wg.common.confirm')}</AlertDialogAction>
					</AlertDialogFooter>
				</AlertDialogContent>
			</AlertDialog>
		</Form>
	)
}
