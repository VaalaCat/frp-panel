export type WireGuardDisplayValue = {
  id?: number
  displayName?: string
  interfaceName?: string
  localAddress?: string
}

export type RouteEdgeRef = { from: number; to: number }

export type RouteChangeSummary = {
  added: RouteEdgeRef[]
  removed: RouteEdgeRef[]
}

const isRouteEdgeRef = (value: unknown): value is RouteEdgeRef => {
  if (value === null || typeof value !== 'object') return false
  const edge = value as Record<string, unknown>
  return (
    typeof edge.from === 'number' &&
    Number.isFinite(edge.from) &&
    Number.isSafeInteger(edge.from) &&
    edge.from > 0 &&
    typeof edge.to === 'number' &&
    Number.isFinite(edge.to) &&
    Number.isSafeInteger(edge.to) &&
    edge.to > 0
  )
}

export const parseRouteChangeSummary = (json?: string): RouteChangeSummary => {
  try {
    const value = JSON.parse(json || '{}') as Partial<RouteChangeSummary> | null
    return {
      added: Array.isArray(value?.added) ? value.added.filter(isRouteEdgeRef) : [],
      removed: Array.isArray(value?.removed) ? value.removed.filter(isRouteEdgeRef) : [],
    }
  } catch {
    return { added: [], removed: [] }
  }
}

export type AddressMode = 'auto' | 'manual'

export type WireGuardEditBase = {
  id: number
  networkId: number
  memberKind?: string
}

export type WireGuardEditValues = {
  displayName: string
  ifName: string
  localAddr: string
  privateKey: string
  listenPort: number
  mtu: number
  dnsServers: string[]
  wsListenPort: number
  tags: string[]
  useGvisorNet: boolean
  backendType: string
  advertisedRoutes: string[]
  advertisedRoutesMasquerade: boolean
}

export type ReadableChoiceItem = { id?: number }

export type ReadableChoiceState<T extends ReadableChoiceItem> = {
  controlledId?: number
  item?: T
  hasDelivered: boolean
  lastDeliveredId?: number
}

export type ReadableChoiceChange<T extends ReadableChoiceItem> =
  | { notify: false }
  | { notify: true; item: T | undefined }

export type ReadableChoiceUpdate<T extends ReadableChoiceItem> = {
  state: ReadableChoiceState<T>
  change: ReadableChoiceChange<T>
}

export type ReadableChoiceOption = {
  value: string
  label: string
}

const unchangedReadableChoice = <T extends ReadableChoiceItem>(
  state: ReadableChoiceState<T>,
): ReadableChoiceUpdate<T> => ({ state, change: { notify: false } })

export const createReadableChoiceState = <T extends ReadableChoiceItem>(
  controlledId?: number,
): ReadableChoiceState<T> => ({ controlledId, hasDelivered: false })

export const updateReadableChoiceID = <T extends ReadableChoiceItem>(
  state: ReadableChoiceState<T>,
  controlledId?: number,
): ReadableChoiceUpdate<T> => {
  if (state.controlledId === controlledId) return unchangedReadableChoice(state)

  const nextState: ReadableChoiceState<T> = {
    controlledId,
    hasDelivered: state.hasDelivered,
    lastDeliveredId: state.lastDeliveredId,
  }
  return controlledId === undefined
    ? {
        state: { controlledId: undefined, hasDelivered: true },
        change: { notify: true, item: undefined },
      }
    : unchangedReadableChoice(nextState)
}

export const chooseReadableItem = <T extends ReadableChoiceItem>(
  state: ReadableChoiceState<T>,
  item: T | undefined,
): ReadableChoiceUpdate<T> => {
  const id = item?.id
  if (id === undefined) {
    return {
      state: { controlledId: undefined, hasDelivered: true },
      change: { notify: true, item: undefined },
    }
  }

  return {
    state: { controlledId: id, item, hasDelivered: true, lastDeliveredId: id },
    change: { notify: true, item },
  }
}

export const acceptLoadedReadableItem = <T extends ReadableChoiceItem>(
  state: ReadableChoiceState<T>,
  item: T,
): ReadableChoiceUpdate<T> => {
  if (item.id === undefined || item.id !== state.controlledId) return unchangedReadableChoice(state)

  const shouldNotify = !state.hasDelivered || state.lastDeliveredId !== item.id
  const nextState = {
    controlledId: item.id,
    item,
    hasDelivered: true,
    lastDeliveredId: item.id,
  }
  return shouldNotify
    ? { state: nextState, change: { notify: true, item } }
    : unchangedReadableChoice(nextState)
}

export const keepReadableChoiceOnLoadFailure = <T extends ReadableChoiceItem>(
  state: ReadableChoiceState<T>,
): ReadableChoiceUpdate<T> => unchangedReadableChoice(state)

export const readableChoiceOptions = <T extends ReadableChoiceItem>(
  state: ReadableChoiceState<T>,
  listedItems: T[],
  unavailableLabel: string,
  itemLabel: (item: T) => string,
): ReadableChoiceOption[] => {
  const options: ReadableChoiceOption[] = []
  const seen = new Set<number>()

  if (state.controlledId !== undefined) {
    const selectedItem = state.item?.id === state.controlledId ? state.item : undefined
    options.push({
      value: String(state.controlledId),
      label: selectedItem ? itemLabel(selectedItem) : unavailableLabel,
    })
    seen.add(state.controlledId)
  }

  for (const item of listedItems) {
    if (item.id === undefined || seen.has(item.id)) continue
    options.push({ value: String(item.id), label: itemLabel(item) })
    seen.add(item.id)
  }

  return options
}

export const wireGuardLabel = (value: WireGuardDisplayValue, unnamedLabel: string): string =>
  value.displayName?.trim() || unnamedLabel

export const endpointAddress = (endpoint: {
  uri?: string
  host?: string
  port?: number
}): string => {
  const uri = endpoint.uri?.trim()
  if (uri) return uri

  const host = endpoint.host?.trim()
  const port = endpoint.port
  if (!host || !Number.isInteger(port) || port === undefined || port < 1 || port > 65535) return ''
  return `${host}:${port}`
}

export const endpointOwnerLabel = (
  displayName: string | undefined,
  unavailableLabel: string,
): string => displayName?.trim() || unavailableLabel

export const linkMemberDisplay = (
  displayName: string | undefined,
  memberExists: boolean,
  unnamedLabel: string,
  missingLabel: string,
): { label: string; navigable: boolean } => {
  if (!memberExists) return { label: missingLabel, navigable: false }
  const name = displayName?.trim()
  return { label: name || unnamedLabel, navigable: true }
}

export const routeMemberLabel = (
  id: number,
  names: Record<number, string>,
  unnamedLabel: string,
  deletedLabel: string,
): string =>
  Object.prototype.hasOwnProperty.call(names, id) ? (names[id]?.trim() || unnamedLabel) : deletedLabel

export const routeMemberDisplayLabel = (
  id: number,
  names: Record<number, string>,
  currentMember: WireGuardDisplayValue | undefined,
  unnamedLabel: string,
  deletedLabel: string,
): string => {
  if (Object.prototype.hasOwnProperty.call(names, id)) {
    return routeMemberLabel(id, names, unnamedLabel, deletedLabel)
  }
  return currentMember ? wireGuardLabel(currentMember, unnamedLabel) : deletedLabel
}

export const wireGuardSecondaryText = (value: WireGuardDisplayValue): string =>
  [value.interfaceName?.trim(), value.localAddress?.trim()].filter(Boolean).join(' · ')

export const createLocalAddress = (mode: AddressMode, value: string): string =>
  mode === 'auto' ? '' : value.trim()

export const nextDefaultDisplayName = (current: string, dirty: boolean, clientID: string): string =>
  dirty ? current : clientID

export const isValidIPv4OrCIDR = (value: string): boolean => {
  const match = /^(\d+)\.(\d+)\.(\d+)\.(\d+)(?:\/(\d+))?$/.exec(value)
  if (!match) return false

  const octets = match.slice(1, 5).map(Number)
  if (octets.some((octet) => !Number.isInteger(octet) || octet < 0 || octet > 255)) return false

  if (match[5] === undefined) return true
  const prefix = Number(match[5])
  return Number.isInteger(prefix) && prefix >= 0 && prefix <= 32
}

export type WireGuardFormErrorKey =
  | 'wg.form.displayNameConflict'
  | 'wg.form.addressConflict'
  | 'wg.form.localAddrNotInCidr'
  | 'wg.form.networkExhausted'

export const wireGuardFormErrorKey = (message: string): WireGuardFormErrorKey | undefined => {
  if (message.includes('already contains member')) return 'wg.form.displayNameConflict'
  if (message.includes('address out of range')) return 'wg.form.localAddrNotInCidr'
  if (message.includes('address already in use')) return 'wg.form.addressConflict'
  if (message.includes('network may be exhausted')) return 'wg.form.networkExhausted'
  return undefined
}

export const wireGuardDownloadName = (
  value: WireGuardDisplayValue,
  unavailableLabel: string,
): string => {
  const safeName = wireGuardLabel(value, unavailableLabel)
    .replace(/[<>:"/\\|?*\u0000-\u001f]/g, '-')
    .replace(/[. ]+$/g, '')
    .trim()
  return safeName || unavailableLabel
}

export const buildWireGuardEditConfig = <TEndpoint>(
  base: WireGuardEditBase,
  clientID: string,
  values: WireGuardEditValues,
  advertisedEndpoints: TEndpoint[],
) => {
  const displayName = values.displayName.trim()
  if (base.memberKind === 'external') {
    if (!displayName || displayName.length > 255) throw new Error('external display name is invalid')
    return {
      id: base.id,
      networkId: base.networkId,
      memberKind: 'external',
      displayName,
      advertisedRoutes: values.advertisedRoutes,
      advertisedRoutesMasquerade: values.advertisedRoutesMasquerade,
      tags: values.tags,
    }
  }

  if (!clientID.trim()) throw new Error('managed client ID is required')
  if (!values.ifName.trim()) throw new Error('managed interface name is required')
  if (!values.privateKey.trim()) throw new Error('managed private key is required')
  if (!isValidIPv4OrCIDR(values.localAddr.trim())) throw new Error('managed local address is required')

  return {
    id: base.id,
    clientId: clientID,
    networkId: base.networkId,
    displayName,
    interfaceName: values.ifName,
    localAddress: values.localAddr,
    privateKey: values.privateKey,
    listenPort: values.listenPort,
    interfaceMtu: values.mtu,
    dnsServers: values.dnsServers,
    advertisedEndpoints,
    wsListenPort: values.wsListenPort,
    tags: values.tags,
    useGvisorNet: values.useGvisorNet,
    backendType: values.backendType,
    advertisedRoutes: values.advertisedRoutes,
    advertisedRoutesMasquerade: values.advertisedRoutesMasquerade,
  }
}
