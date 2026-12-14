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
import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { MultiSelect } from '@/components/multi-select'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'

import { getUpstreamChannels } from '../api'
import {
  SettingsForm,
  SettingsSwitchField,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'
import {
  contentFilterSchema,
  defaultContentFilter,
  parseContentFilter,
  parseContentFilterUserIds,
  type ContentFilterConfig,
} from './content-filter-config'
import { ContentFilterDiagnostics } from './content-filter-diagnostics'
import { ContentFilterRules } from './content-filter-rules'

export function ContentFilterSection(props: { raw: string }) {
  const { t } = useTranslation()
  const parsed = useMemo(() => {
    try {
      return { config: parseContentFilter(props.raw), valid: true }
    } catch {
      return { config: defaultContentFilter(), valid: false }
    }
  }, [props.raw])
  const form = useForm<ContentFilterConfig>({
    resolver: zodResolver(contentFilterSchema),
    defaultValues: parsed.config,
  })
  const update = useUpdateOption()
  const [rulesValid, setRulesValid] = useState(true)
  const [userIdsDraft, setUserIdsDraft] = useState(
    () => parsed.config.user_ids?.join(', ') ?? ''
  )
  const channels = useQuery({
    queryKey: ['content-filter-channels'],
    queryFn: getUpstreamChannels,
    select: (result) => result.data.filter((channel) => channel.id > 0),
  })
  useEffect(() => {
    form.reset(parsed.config)
    setUserIdsDraft(parsed.config.user_ids?.join(', ') ?? '')
  }, [parsed.config, form])
  const config = form.watch()
  const userIds = parseContentFilterUserIds(userIdsDraft)
  const userIdsValid = config.user_ids === null || userIds !== null
  const channelOptions = (channels.data ?? []).map((channel) => ({
    value: String(channel.id),
    label: `${channel.id} · ${channel.name}`,
  }))
  const save = form.handleSubmit(async (values) => {
    if (!rulesValid || !userIdsValid) return
    await update.mutateAsync({
      key: 'ContentFilter',
      value: JSON.stringify(values),
    })
  })

  if (!parsed.valid) {
    return <ErrorState title={t('Invalid content filter configuration')} />
  }

  return (
    <SettingsSection title={t('Content Filtering')}>
      <Form {...form}>
        <SettingsForm onSubmit={save}>
          <SettingsPageFormActions
            onSave={save}
            isSaving={update.isPending}
            isSaveDisabled={!rulesValid || !userIdsValid}
          />
          <SettingsSwitchField
            controlId='content-filter-enabled'
            label={t('Enable filtering')}
            checked={config.enabled}
            onCheckedChange={(value) =>
              form.setValue('enabled', value, { shouldDirty: true })
            }
          />
          <FormField
            control={form.control}
            name='mode'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Filter action')}</FormLabel>
                <Select
                  value={field.value}
                  onValueChange={(value) => field.onChange(value)}
                  items={[
                    { value: 'block', label: t('Block matching requests') },
                    { value: 'observe', label: t('Record matches only') },
                  ]}
                >
                  <FormControl>
                    <SelectTrigger className='w-full sm:w-64'>
                      <SelectValue />
                    </SelectTrigger>
                  </FormControl>
                  <SelectContent>
                    <SelectItem value='block'>
                      {t('Block matching requests')}
                    </SelectItem>
                    <SelectItem value='observe'>
                      {t('Record matches only')}
                    </SelectItem>
                  </SelectContent>
                </Select>
                <FormMessage />
              </FormItem>
            )}
          />
          <SettingsSwitchField
            controlId='content-filter-all-users'
            label={t('Apply to all users')}
            checked={config.user_ids === null}
            onCheckedChange={(value) =>
              form.setValue('user_ids', value ? null : (userIds ?? []), {
                shouldDirty: true,
              })
            }
          />
          {config.user_ids !== null && (
            <div className='space-y-2'>
              <Label htmlFor='content-filter-user-ids'>{t('User IDs')}</Label>
              <Input
                id='content-filter-user-ids'
                value={userIdsDraft}
                placeholder={t('Comma-separated user IDs')}
                aria-invalid={!userIdsValid}
                aria-describedby='content-filter-user-ids-message'
                onChange={(event) => {
                  const draft = event.target.value
                  setUserIdsDraft(draft)
                  const ids = parseContentFilterUserIds(draft)
                  if (ids !== null) {
                    form.setValue('user_ids', ids, { shouldDirty: true })
                  }
                }}
              />
              <p
                id='content-filter-user-ids-message'
                role={userIdsValid ? undefined : 'alert'}
                className={
                  userIdsValid
                    ? 'text-muted-foreground text-sm'
                    : 'text-destructive text-sm'
                }
              >
                {userIdsValid
                  ? t('An empty list matches no users.')
                  : t('Enter up to 10,000 valid positive user IDs.')}
              </p>
            </div>
          )}
          <SettingsSwitchField
            controlId='content-filter-all-channels'
            label={t('Apply to all channels')}
            checked={config.all_channels}
            onCheckedChange={(value) =>
              form.setValue('all_channels', value, { shouldDirty: true })
            }
          />
          {!config.all_channels && (
            <FormField
              control={form.control}
              name='channel_ids'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Selected channels')}</FormLabel>
                  <FormControl>
                    <MultiSelect
                      options={channelOptions}
                      selected={field.value.map(String)}
                      onChange={(ids) => field.onChange(ids.map(Number))}
                      maxVisibleChips={5}
                      disabled={channels.isPending || channels.isError}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          )}
          {channels.isError && (
            <ErrorState
              title={t('Failed to load channels')}
              onRetry={() => channels.refetch()}
            />
          )}
          <SettingsSwitchField
            controlId='content-filter-all-models'
            label={t('Apply to all models')}
            checked={config.all_models}
            onCheckedChange={(value) =>
              form.setValue('all_models', value, { shouldDirty: true })
            }
          />
          {!config.all_models && (
            <>
              <FormField
                control={form.control}
                name='model_families'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Model families')}</FormLabel>
                    <FormControl>
                      <MultiSelect
                        options={[
                          { value: 'gpt', label: 'GPT / Codex' },
                          { value: 'claude', label: 'Claude' },
                          { value: 'gemini', label: 'Gemini' },
                        ]}
                        selected={field.value}
                        onChange={field.onChange}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name='models'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Additional model names')}</FormLabel>
                    <FormControl>
                      <MultiSelect
                        options={[]}
                        selected={field.value}
                        onChange={field.onChange}
                        allowCreate
                        maxVisibleChips={5}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </>
          )}
          <FormField
            control={form.control}
            name='rules'
            render={({ field }) => (
              <FormItem>
                <ContentFilterRules
                  rules={field.value}
                  onChange={field.onChange}
                  onValidityChange={setRulesValid}
                />
                <FormMessage />
              </FormItem>
            )}
          />
        </SettingsForm>
      </Form>
      <ContentFilterDiagnostics config={config} />
    </SettingsSection>
  )
}
