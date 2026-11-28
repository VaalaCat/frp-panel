import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Label } from '@/components/ui/label'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'
import { toast } from 'sonner'
import { createNetwork, updateNetwork } from '@/api/wg'
import { CreateNetworkRequest, UpdateNetworkRequest } from '@/lib/pb/api_wg'
import { AclConfig } from '@/lib/pb/types_wg'

type DisableField = 'name' | 'cidr' | 'acl'

// RoutingPolicyParams 与 models.RoutingPolicyParams（Go）保持一致的 json tag。
type RoutingPolicyParams = {
  pinned_edge_discount: number
  route_switch_cooldown_sec: number
  latency_bucket_ms: number
  inverse_bandwidth_weight: number
}

const parseRoutingPolicyOverride = (raw?: string) => {
  const empty = { pinnedDiscount: '', cooldownSec: '', latencyBucket: '', bwWeight: '' }
  if (!raw) return empty
  try {
    const parsed = JSON.parse(raw) as Partial<RoutingPolicyParams>
    return {
      pinnedDiscount: parsed.pinned_edge_discount ? String(parsed.pinned_edge_discount) : '',
      cooldownSec: parsed.route_switch_cooldown_sec ? String(parsed.route_switch_cooldown_sec) : '',
      latencyBucket: parsed.latency_bucket_ms ? String(parsed.latency_bucket_ms) : '',
      bwWeight: parsed.inverse_bandwidth_weight ? String(parsed.inverse_bandwidth_weight) : '',
    }
  } catch (e) {
    return empty
  }
}

export default function NetworkForm({
  mode,
  networkId,
  initial,
  disableFields,
  submitText,
  onSuccess,
  onError,
}: {
  mode: 'create' | 'edit'
  networkId?: number
  initial?: { name?: string; cidr?: string; aclString?: string; routingPolicyOverride?: string }
  disableFields?: DisableField[]
  submitText?: string
  onSuccess?: () => void
  onError?: (err: Error) => void
}) {
  const { t } = useTranslation()
  const [name, setName] = useState(initial?.name ?? '')
  const [cidr, setCidr] = useState(initial?.cidr ?? '')
  const [aclString, setAclString] = useState(initial?.aclString ?? '')
  const [loading, setLoading] = useState(false)
  const initialPolicy = parseRoutingPolicyOverride(initial?.routingPolicyOverride)
  const [pinnedDiscount, setPinnedDiscount] = useState(initialPolicy.pinnedDiscount)
  const [cooldownSec, setCooldownSec] = useState(initialPolicy.cooldownSec)
  const [latencyBucket, setLatencyBucket] = useState(initialPolicy.latencyBucket)
  const [bwWeight, setBwWeight] = useState(initialPolicy.bwWeight)

  useEffect(() => {
    setName(initial?.name ?? '')
    setCidr(initial?.cidr ?? '')
    setAclString(initial?.aclString ?? '')
    const policy = parseRoutingPolicyOverride(initial?.routingPolicyOverride)
    setPinnedDiscount(policy.pinnedDiscount)
    setCooldownSec(policy.cooldownSec)
    setLatencyBucket(policy.latencyBucket)
    setBwWeight(policy.bwWeight)
  }, [initial?.name, initial?.cidr, initial?.aclString, initial?.routingPolicyOverride])

  const buildRoutingPolicyOverride = (): string => {
    const params: RoutingPolicyParams = {
      pinned_edge_discount: parseFloat(pinnedDiscount) || 0,
      route_switch_cooldown_sec: parseInt(cooldownSec, 10) || 0,
      latency_bucket_ms: parseInt(latencyBucket, 10) || 0,
      inverse_bandwidth_weight: parseFloat(bwWeight) || 0,
    }
    return JSON.stringify(params)
  }

  const parseAcl = (text: string): AclConfig | undefined => {
    const trimmed = (text || '').trim()
    if (!trimmed) return undefined
    try {
      const parsed = JSON.parse(trimmed)
      if (parsed && typeof parsed === 'object') {
        return parsed as AclConfig
      }
      toast.error(t('wg.networkForm.invalidAcl') as string)
      return undefined
    } catch (e) {
      toast.error(t('wg.networkForm.invalidAcl') as string)
      return undefined
    }
  }

  const disabled = (key: DisableField) => !!disableFields?.includes(key)

  const onSubmit = async () => {
    if (!name || !cidr) return
    if (mode === 'edit' && !networkId) return
    setLoading(true)
    try {
      const acl = parseAcl(aclString)
      const routingPolicyOverride = buildRoutingPolicyOverride()
      if (mode === 'create') {
        await createNetwork(
          CreateNetworkRequest.create({ network: { name, cidr, acl, routingPolicyOverride } })
        )
      } else {
        await updateNetwork(
          UpdateNetworkRequest.create({ network: { id: networkId!, name, cidr, acl, routingPolicyOverride } })
        )
      }
      toast.success(t('common.success'))
      onSuccess?.()
      if (mode === 'create') {
        setName('')
        setCidr('')
        setAclString('')
        setPinnedDiscount('')
        setCooldownSec('')
        setLatencyBucket('')
        setBwWeight('')
      }
    } catch (e: any) {
      onError?.(e)
      toast.error(e?.message || String(e))
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="flex flex-col gap-3">
      <div className="flex gap-2 items-end">
        <div className="flex-1">
          <Label className="block text-sm mb-1">{t('wg.networkForm.name')}</Label>
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="wg-net" disabled={disabled('name')} />
        </div>
        <div className="flex-1">
          <Label className="block text-sm mb-1">{t('wg.networkForm.cidr')}</Label>
          <Input value={cidr} onChange={(e) => setCidr(e.target.value)} placeholder="10.10.0.0/24" disabled={disabled('cidr')} />
        </div>
      </div>
      <div>
        <Label className="block text-sm mb-1">{t('wg.networkForm.acl')}</Label>
        <Textarea
          value={aclString}
          onChange={(e) => setAclString(e.target.value)}
          placeholder={t('wg.networkForm.aclPlaceholder') as string}
          className="h-28"
          disabled={disabled('acl')}
        />
      </div>
      <Collapsible>
        <CollapsibleTrigger asChild>
          <Button variant="ghost" size="sm" className="w-fit px-0 text-sm text-muted-foreground">
            {t('wg.network.routingPolicy.title')}
          </Button>
        </CollapsibleTrigger>
        <CollapsibleContent className="grid grid-cols-2 gap-2 pt-2 sm:grid-cols-4">
          <div>
            <Label className="block text-sm mb-1">{t('wg.network.routingPolicy.pinnedDiscount')}</Label>
            <Input
              type="number"
              step="0.01"
              value={pinnedDiscount}
              onChange={(e) => setPinnedDiscount(e.target.value)}
              placeholder="0.8"
            />
          </div>
          <div>
            <Label className="block text-sm mb-1">{t('wg.network.routingPolicy.cooldownSec')}</Label>
            <Input
              type="number"
              value={cooldownSec}
              onChange={(e) => setCooldownSec(e.target.value)}
              placeholder="180"
            />
          </div>
          <div>
            <Label className="block text-sm mb-1">{t('wg.network.routingPolicy.latencyBucket')}</Label>
            <Input
              type="number"
              value={latencyBucket}
              onChange={(e) => setLatencyBucket(e.target.value)}
              placeholder="5"
            />
          </div>
          <div>
            <Label className="block text-sm mb-1">{t('wg.network.routingPolicy.bwWeight')}</Label>
            <Input
              type="number"
              value={bwWeight}
              onChange={(e) => setBwWeight(e.target.value)}
              placeholder="50"
            />
          </div>
        </CollapsibleContent>
      </Collapsible>
      <div className="flex justify-end">
        <Button disabled={loading || !name || !cidr} onClick={onSubmit}>
          {submitText ?? t('wg.networkForm.submit')}
        </Button>
      </div>
    </div>
  )
}

