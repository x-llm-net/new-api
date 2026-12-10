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
import { Upload } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { MultiSelect } from '@/components/multi-select'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { handleServerError } from '@/lib/handle-server-error'

import {
  mergeContentFilterRules,
  type ContentFilterRule,
} from './content-filter-config'

export function ContentFilterRules(props: {
  rules: ContentFilterRule[]
  onChange: (rules: ContentFilterRule[]) => void
  onValidityChange: (valid: boolean) => void
}) {
  const { t } = useTranslation()
  const fileInput = useRef<HTMLInputElement>(null)
  const [draft, setDraft] = useState<string | null>(null)
  const [error, setError] = useState('')
  const options = props.rules.map((rule) => ({
    value: rule.id,
    label: rule.text,
  }))

  function apply(text: string) {
    try {
      props.onChange(mergeContentFilterRules(text, props.rules))
      setDraft(null)
      setError('')
      props.onValidityChange(true)
    } catch {
      setError(
        t('Use at most 5000 keywords, with at most 512 characters per keyword.')
      )
      props.onValidityChange(false)
    }
  }

  return (
    <div className='min-w-0 space-y-4'>
      <div className='flex items-center justify-between gap-3'>
        <Label htmlFor='content-filter-keywords'>{t('Blocked keywords')}</Label>
        <Button
          type='button'
          variant='outline'
          size='sm'
          onClick={() => fileInput.current?.click()}
        >
          <Upload aria-hidden='true' />
          {t('Import TXT')}
        </Button>
        <Input
          ref={fileInput}
          className='hidden'
          type='file'
          accept='.txt,text/plain'
          aria-label={t('Import TXT')}
          onChange={async (event) => {
            const file = event.target.files?.[0]
            event.target.value = ''
            if (!file) return
            if (file.size > 2 * 1024 * 1024) {
              setError(t('The keyword file must be at most 2 MiB.'))
              return
            }
            try {
              const text = await file.text()
              // Import merges with current rules and preserves existing switches.
              apply([...props.rules.map((rule) => rule.text), text].join('\n'))
            } catch (error) {
              handleServerError(error)
            }
          }}
        />
      </div>
      <Textarea
        id='content-filter-keywords'
        className='field-sizing-fixed min-h-48'
        rows={10}
        value={draft ?? props.rules.map((rule) => rule.text).join('\n')}
        aria-invalid={Boolean(error)}
        aria-describedby={error ? 'content-filter-keyword-error' : undefined}
        onChange={(event) => {
          setDraft(event.target.value)
          try {
            props.onChange(
              mergeContentFilterRules(event.target.value, props.rules)
            )
            setError('')
            props.onValidityChange(true)
          } catch {
            setError(
              t(
                'Use at most 5000 keywords, with at most 512 characters per keyword.'
              )
            )
            props.onValidityChange(false)
          }
        }}
        onBlur={() => {
          if (draft !== null) apply(draft)
        }}
      />
      {error && (
        <p
          id='content-filter-keyword-error'
          role='alert'
          className='text-destructive text-sm'
        >
          {error}
        </p>
      )}
      <div className='space-y-2'>
        <Label htmlFor='content-filter-disabled-rules'>
          {t('Disabled keywords')}
        </Label>
        <MultiSelect
          id='content-filter-disabled-rules'
          options={options}
          selected={props.rules
            .filter((rule) => !rule.enabled)
            .map((rule) => rule.id)}
          maxVisibleChips={3}
          onChange={(ids) => {
            const disabled = new Set(ids)
            props.onChange(
              props.rules.map((rule) => ({
                ...rule,
                enabled: !disabled.has(rule.id),
              }))
            )
          }}
        />
      </div>
      <div className='space-y-2'>
        <Label htmlFor='content-filter-word-rules'>
          {t('English whole-word rules')}
        </Label>
        <MultiSelect
          id='content-filter-word-rules'
          options={options.filter((option) =>
            /^[A-Za-z0-9_][\x20-\x7e]*[A-Za-z0-9_]$|^[A-Za-z0-9_]$/.test(
              option.label
            )
          )}
          selected={props.rules
            .filter((rule) => rule.mode === 'word')
            .map((rule) => rule.id)}
          maxVisibleChips={3}
          onChange={(ids) => {
            const wholeWords = new Set(ids)
            props.onChange(
              props.rules.map((rule) => ({
                ...rule,
                mode: wholeWords.has(rule.id) ? 'word' : 'substring',
              }))
            )
          }}
        />
      </div>
    </div>
  )
}
