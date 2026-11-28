import type { WireGuardLinkDialMode } from '@/lib/pb/types_wg'

const activeDialMode = 2 as WireGuardLinkDialMode

export interface WireGuardLinkPayloadValues {
  fromWireguardId: number
  toWireguardId: number
  upBandwidthMbps: number
  downBandwidthMbps: number
  latencyMs: number
  active: boolean
  dialMode: WireGuardLinkDialMode
  toEndpointId?: number
}

export const buildWireGuardLinkPayload = (values: WireGuardLinkPayloadValues) => ({
  fromWireguardId: values.fromWireguardId,
  toWireguardId: values.toWireguardId,
  upBandwidthMbps: values.upBandwidthMbps,
  downBandwidthMbps: values.downBandwidthMbps,
  latencyMs: values.latencyMs,
  active: values.active,
  dialMode: values.dialMode,
  toEndpoint: {
    id: values.dialMode === activeDialMode && values.toEndpointId ? values.toEndpointId : 0,
  },
})
