/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'

import {
  getImageStudioProtocols,
  getStudioCatalog,
  getStudioTokens,
} from '../api'
import { loadStudioSettings, saveStudioSettings } from '../lib/storage'
import type { ImageProtocol, StudioModel, StudioSettings } from '../types'

function isImageModel(
  model: StudioModel,
  protocols: Record<string, ImageProtocol>
): boolean {
  return (
    Object.hasOwn(protocols, model.id) ||
    model.supported_endpoint_types?.some((endpoint) =>
      /image/i.test(endpoint)
    ) === true ||
    /image|dall-e|flux|seedream|imagen/i.test(model.id)
  )
}

export function useStudioSettings(scope: string) {
  const [settings, setSettings] = useState(() => loadStudioSettings(scope))
  const [storageError, setStorageError] = useState(false)
  const tokensQuery = useQuery({
    queryKey: ['image-studio-tokens', scope],
    queryFn: getStudioTokens,
    retry: false,
  })
  const protocolsQuery = useQuery({
    queryKey: ['image-studio-protocols', scope],
    queryFn: ({ signal }) => getImageStudioProtocols(signal),
    retry: false,
  })
  const protocols = protocolsQuery.data
  const tokens = tokensQuery.data
  const chatToken = tokens?.find((token) => token.id === settings.chatTokenId)
  const imageToken = tokens?.find(
    (token) => token.id === (settings.imageTokenId ?? settings.chatTokenId)
  )
  const chatCatalog = useQuery({
    queryKey: ['image-studio-models', scope, chatToken?.id],
    queryFn: ({ signal }) => getStudioCatalog(chatToken?.id ?? 0, signal),
    enabled: Boolean(chatToken),
    retry: false,
  })
  const imageCatalog = useQuery({
    queryKey: ['image-studio-models', scope, imageToken?.id],
    queryFn: ({ signal }) => getStudioCatalog(imageToken?.id ?? 0, signal),
    enabled: Boolean(imageToken),
    retry: false,
  })

  useEffect(() => {
    if (tokens?.length === 1 && settings.chatTokenId === null) {
      setSettings((current) => ({ ...current, chatTokenId: tokens[0].id }))
    }
  }, [tokens, settings.chatTokenId])
  useEffect(() => {
    if (!settings.chatModel && protocols && chatCatalog.data?.length) {
      const model =
        chatCatalog.data.find((item) => !isImageModel(item, protocols)) ??
        chatCatalog.data[0]
      setSettings((current) => ({ ...current, chatModel: model.id }))
    }
  }, [chatCatalog.data, protocols, settings.chatModel])
  useEffect(() => {
    if (!settings.imageModel && protocols && imageCatalog.data?.length) {
      const model =
        imageCatalog.data.find((item) => item.id === 'gpt-image-2.5') ??
        imageCatalog.data.find((item) => isImageModel(item, protocols))
      if (model) {
        setSettings((current) => ({ ...current, imageModel: model.id }))
      }
    }
  }, [imageCatalog.data, protocols, settings.imageModel])
  useEffect(() => {
    try {
      saveStudioSettings(scope, settings)
      setStorageError(false)
    } catch {
      setStorageError(true)
    }
  }, [scope, settings])

  const update = (next: Partial<StudioSettings>) =>
    setSettings((current) => ({ ...current, ...next }))
  const ready = Boolean(
    protocols &&
    !protocolsQuery.isError &&
    chatToken &&
    imageToken &&
    chatCatalog.data?.some((model) => model.id === settings.chatModel) &&
    imageCatalog.data?.some((model) => model.id === settings.imageModel)
  )
  const imageModels = imageCatalog.data ?? []
  const imageProtocol =
    protocols && Object.hasOwn(protocols, settings.imageModel)
      ? protocols[settings.imageModel]
      : 'images'
  return {
    settings,
    imageProtocol,
    update,
    tokens: tokens ?? [],
    chatToken,
    imageToken,
    chatModels: chatCatalog.data ?? [],
    imageModels: protocols
      ? [...imageModels].sort(
          (a, b) =>
            Number(isImageModel(b, protocols)) -
            Number(isImageModel(a, protocols))
        )
      : imageModels,
    loading:
      protocolsQuery.isFetching ||
      tokensQuery.isFetching ||
      chatCatalog.isFetching ||
      imageCatalog.isFetching,
    error:
      protocolsQuery.error ??
      tokensQuery.error ??
      chatCatalog.error ??
      imageCatalog.error,
    storageError,
    ready,
    refresh: () => {
      void protocolsQuery.refetch()
      void tokensQuery.refetch()
      if (chatToken) void chatCatalog.refetch()
      if (imageToken && imageToken.id !== chatToken?.id) {
        void imageCatalog.refetch()
      }
    },
  }
}
