'use client'

import React from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { getEndpoint, listEndpoints } from '@/api/wg'
import { GetEndpointRequest } from '@/lib/pb/api_wg'
import { Endpoint } from '@/lib/pb/types_wg'
import {
  acceptLoadedReadableItem,
  chooseReadableItem,
  createReadableChoiceState,
  keepReadableChoiceOnLoadFailure,
  readableChoiceOptions,
  ReadableChoiceUpdate,
  updateReadableChoiceID,
} from '@/lib/wg-display'
import { Combobox } from './combobox'
import { useTranslation } from 'react-i18next'

export interface EndpointSelectorProps {
  clientID: string
  endpointID?: number
  setEndpointID: (id?: number) => void
  onOpenChange?: () => void
}

export const EndpointSelector: React.FC<EndpointSelectorProps> = ({ clientID, endpointID, setEndpointID, onOpenChange }) => {
  const { t } = useTranslation()
  const [keyword, setKeyword] = React.useState('')
  const [choiceState, setChoiceState] = React.useState(() => createReadableChoiceState<Endpoint>(endpointID))
  const choiceStateRef = React.useRef(choiceState)

  const { data, isFetching } = useQuery({
    queryKey: ['listEndpoints', clientID, keyword],
    queryFn: () =>
      listEndpoints({
        page: 1,
        pageSize: 50,
        clientId: clientID,
        keyword: keyword || undefined,
      }),
    placeholderData: keepPreviousData,
    enabled: !!clientID,
  })

  const {
    data: selectedData,
    isError: selectedIsError,
    isFetching: selectedIsFetching,
    isSuccess: selectedIsSuccess,
  } = useQuery({
    queryKey: ['getEndpoint', endpointID],
    queryFn: () => getEndpoint(GetEndpointRequest.create({ id: endpointID })),
    enabled: !!endpointID,
    retry: false,
  })

  const saveChoiceUpdate = React.useCallback((update: ReadableChoiceUpdate<Endpoint>) => {
    choiceStateRef.current = update.state
    setChoiceState(update.state)
  }, [])

  React.useEffect(() => {
    saveChoiceUpdate(updateReadableChoiceID(choiceStateRef.current, endpointID))
  }, [endpointID, saveChoiceUpdate])

  React.useEffect(() => {
    if (!endpointID) return

    const fetched = selectedData?.endpoint
    const update = selectedIsSuccess && fetched
      ? acceptLoadedReadableItem(choiceStateRef.current, fetched)
      : keepReadableChoiceOnLoadFailure(choiceStateRef.current)
    if (selectedIsError || selectedIsSuccess) saveChoiceUpdate(update)
  }, [endpointID, selectedData?.endpoint, selectedIsError, selectedIsSuccess, saveChoiceUpdate])

  const displayState = choiceState.controlledId === endpointID
    ? choiceState
    : createReadableChoiceState<Endpoint>(endpointID)
  const listedEndpoints = data?.endpoints ?? []
  const endpointItemLabel = (endpoint: Endpoint) => [
    endpoint.uri?.trim() || `${endpoint.host}:${endpoint.port}`,
    endpoint.wireguardDisplayName?.trim(),
  ].filter(Boolean).join(' / ')
  const items = readableChoiceOptions(
    displayState,
    listedEndpoints,
    t('wg.display.nameUnavailable'),
    endpointItemLabel,
  )

  const handleValueChange = (nextValue: string) => {
    const selected = nextValue
      ? [displayState.item, ...listedEndpoints].find((endpoint) => String(endpoint?.id) === nextValue)
      : undefined
    saveChoiceUpdate(chooseReadableItem(choiceStateRef.current, selected))
    setEndpointID(selected?.id)
  }

  return (
    <Combobox
      placeholder={t('wg.selector.endpoint') as string}
      dataList={items}
      value={displayState.controlledId !== undefined ? String(displayState.controlledId) : ''}
      setValue={handleValueChange}
      onKeyWordChange={setKeyword}
      onOpenChange={onOpenChange}
      isLoading={isFetching || selectedIsFetching}
    />
  )
}
