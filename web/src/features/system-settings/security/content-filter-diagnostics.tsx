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
import { useMutation, useQuery } from '@tanstack/react-query'
import { Play, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { StaticDataTable } from '@/components/data-table'
import { ErrorState } from '@/components/error-state'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { api } from '@/lib/api'
import { formatDateTimeStr, formatNumber } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'

import type { ContentFilterConfig } from './content-filter-config'

type Hit = {
  time: string
  request_id: string
  user_id: number
  channel_id: number
  model: string
  mapped_model: string
  version: string
  rule_id: string
  field: string
  mode: string
  elapsed_us: number
}
type FilterStatus = {
  version: string
  scanned: number
  blocked: number
  observed: number
  hits: Hit[]
}
type Preview = { matched: boolean; rule_id: string; version: string }
type Result<T> = { success: boolean; message?: string; data: T }

export function ContentFilterDiagnostics(props: {
  config: ContentFilterConfig
}) {
  const { t } = useTranslation()
  const [text, setText] = useState('')
  const status = useQuery({
    queryKey: ['content-filter-status'],
    queryFn: async () => {
      const response = await api.get<Result<FilterStatus>>(
        '/api/option/content_filter/status'
      )
      return requireServerSuccess(response.data).data
    },
  })
  const preview = useMutation({
    mutationFn: async () => {
      const response = await api.post<Result<Preview>>(
        '/api/option/content_filter/preview',
        { config: props.config, text }
      )
      return requireServerSuccess(response.data).data
    },
  })

  return (
    <div className='min-w-0 space-y-6 border-t pt-6'>
      <div className='space-y-3'>
        <Label htmlFor='content-filter-preview'>{t('Keyword preview')}</Label>
        <Textarea
          id='content-filter-preview'
          rows={3}
          maxLength={1024 * 1024}
          value={text}
          onChange={(event) => {
            setText(event.target.value)
            preview.reset()
          }}
        />
        <Button
          type='button'
          variant='outline'
          disabled={preview.isPending || !text.trim()}
          onClick={() => preview.mutate()}
        >
          <Play aria-hidden='true' />
          {t('Check draft keywords')}
        </Button>
        {preview.data && (
          <p role='status' className='text-sm'>
            {preview.data.matched
              ? `${t('Matched rule')}: ${preview.data.rule_id}`
              : t('No keyword matched')}
          </p>
        )}
      </div>
      <div className='space-y-3'>
        <div className='flex flex-wrap items-center justify-between gap-3'>
          <h4 className='text-sm font-medium'>{t('Recent filter matches')}</h4>
          <Button
            type='button'
            size='icon'
            variant='outline'
            aria-label={t('Refresh filter matches')}
            title={t('Refresh filter matches')}
            disabled={status.isFetching}
            onClick={() => status.refetch()}
          >
            <RefreshCw aria-hidden='true' />
          </Button>
        </div>
        {status.data && (
          <p className='text-muted-foreground text-sm'>
            {t('Scanned')}: {formatNumber(status.data.scanned)} · {t('Blocked')}
            : {formatNumber(status.data.blocked)} · {t('Observed')}:{' '}
            {formatNumber(status.data.observed)}
          </p>
        )}
        {status.isError ? (
          <ErrorState onRetry={() => status.refetch()} />
        ) : (
          <StaticDataTable<Hit>
            data={status.data?.hits ?? []}
            getRowKey={(hit, index) =>
              `${hit.request_id}-${hit.channel_id}-${index}`
            }
            emptyContent={
              status.isPending ? t('Loading...') : t('No filter matches')
            }
            className='max-h-96 overflow-auto'
            columns={[
              {
                id: 'time',
                header: t('Time'),
                cell: (hit) => formatDateTimeStr(new Date(hit.time)),
              },
              { id: 'user', header: t('User ID'), cell: (hit) => hit.user_id },
              {
                id: 'channel',
                header: t('Channel ID'),
                cell: (hit) => hit.channel_id,
              },
              {
                id: 'model',
                header: t('Model'),
                cell: (hit) =>
                  hit.model === hit.mapped_model
                    ? hit.model
                    : `${hit.model} → ${hit.mapped_model}`,
              },
              {
                id: 'rule',
                header: t('Matched rule'),
                cell: (hit) => `${hit.version}:${hit.rule_id}`,
              },
              { id: 'field', header: t('Field'), cell: (hit) => hit.field },
              {
                id: 'action',
                header: t('Filter action'),
                cell: (hit) =>
                  hit.mode === 'block' ? t('Blocked') : t('Observed'),
              },
              {
                id: 'request',
                header: t('Request ID'),
                cell: (hit) => hit.request_id,
              },
            ]}
          />
        )}
      </div>
    </div>
  )
}
