'use client'

import React from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { getWireGuard, listWireGuards } from '@/api/wg'
import { GetWireGuardRequest } from '@/lib/pb/api_wg'
import { WireGuardConfig } from '@/lib/pb/types_wg'
import {
  acceptLoadedReadableItem,
  chooseReadableItem,
  createReadableChoiceState,
  keepReadableChoiceOnLoadFailure,
  readableChoiceOptions,
  ReadableChoiceUpdate,
  updateReadableChoiceID,
  wireGuardLabel,
  wireGuardSecondaryText,
} from '@/lib/wg-display'
import { Combobox } from './combobox'
import { useTranslation } from 'react-i18next'

export interface WireGuardSelectorProps {
  clientID?: string
  networkID?: number
  wireguardID?: number
  setWireguardID: (id?: number) => void
  onWireGuardChange?: (wireguard: WireGuardConfig | undefined) => void
  onOpenChange?: () => void
}

export const WireGuardSelector: React.FC<WireGuardSelectorProps> = ({
  clientID,
  networkID,
  wireguardID,
  setWireguardID,
  onWireGuardChange,
  onOpenChange,
}) => {
  const { t } = useTranslation()
  const [keyword, setKeyword] = React.useState('')
  const [choiceState, setChoiceState] = React.useState(() => createReadableChoiceState<WireGuardConfig>(wireguardID))
  const choiceStateRef = React.useRef(choiceState)
  const onWireGuardChangeRef = React.useRef(onWireGuardChange)

  React.useEffect(() => {
    onWireGuardChangeRef.current = onWireGuardChange
  }, [onWireGuardChange])

  const { data, refetch, isFetching } = useQuery({
    queryKey: ['listWireGuards', clientID, networkID, keyword],
    queryFn: () =>
      listWireGuards({
        page: 1,
        pageSize: 50,
        clientId: clientID,
        networkId: networkID,
        keyword: keyword || undefined,
      }),
    placeholderData: keepPreviousData,
  })

  const {
    data: selectedData,
    isError: selectedIsError,
    isFetching: selectedIsFetching,
    isSuccess: selectedIsSuccess,
  } = useQuery({
    queryKey: ['getWireGuard', wireguardID],
    queryFn: () => getWireGuard(GetWireGuardRequest.create({ id: wireguardID })),
    enabled: !!wireguardID,
    retry: false,
  })

  const saveChoiceUpdate = React.useCallback((update: ReadableChoiceUpdate<WireGuardConfig>) => {
    choiceStateRef.current = update.state
    setChoiceState(update.state)
    if (update.change.notify) onWireGuardChangeRef.current?.(update.change.item)
  }, [])

  React.useEffect(() => {
    saveChoiceUpdate(updateReadableChoiceID(choiceStateRef.current, wireguardID))
  }, [wireguardID, saveChoiceUpdate])

  React.useEffect(() => {
    if (!wireguardID) return

    const fetched = selectedData?.wireguardConfig
    const update = selectedIsSuccess && fetched
      ? acceptLoadedReadableItem(choiceStateRef.current, fetched)
      : keepReadableChoiceOnLoadFailure(choiceStateRef.current)
    if (selectedIsError || selectedIsSuccess) saveChoiceUpdate(update)
  }, [wireguardID, selectedData?.wireguardConfig, selectedIsError, selectedIsSuccess, saveChoiceUpdate])

  const displayState = choiceState.controlledId === wireguardID
    ? choiceState
    : createReadableChoiceState<WireGuardConfig>(wireguardID)
  const listedWireGuards = data?.wireguardConfigs ?? []
  const wireGuardItemLabel = (wireguard: WireGuardConfig) => [
    wireGuardLabel(wireguard, t('wg.display.unnamedMember')),
    wireGuardSecondaryText(wireguard),
    wireguard.networkName,
  ].filter(Boolean).join(' / ')
  const items = readableChoiceOptions(
    displayState,
    listedWireGuards,
    t('wg.display.nameUnavailable'),
    wireGuardItemLabel,
  )

  const handleValueChange = (nextValue: string) => {
    const selected = nextValue
      ? [displayState.item, ...listedWireGuards].find((wireguard) => String(wireguard?.id) === nextValue)
      : undefined
    saveChoiceUpdate(chooseReadableItem(choiceStateRef.current, selected))
    setWireguardID(selected?.id)
  }

  return (
    <Combobox
      placeholder={t('wg.selector.clientWireguards') as string}
      dataList={items}
      value={displayState.controlledId !== undefined ? String(displayState.controlledId) : ''}
      setValue={handleValueChange}
      onKeyWordChange={setKeyword}
      onOpenChange={() => {
        onOpenChange?.()
        refetch()
      }}
      isLoading={isFetching || selectedIsFetching}
    />
  )
}
