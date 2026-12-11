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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'

import { updateFuguiPaymentSettings } from '../api'
import { SettingsSection } from '../components/settings-section'
import type { FuguiPaymentSettingsStatus } from '../types'

interface Props {
  defaultValues: FuguiPaymentSettingsStatus
}

export function FuguiPaymentSettingsSection({ defaultValues }: Props) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [enabled, setEnabled] = useState(defaultValues.enabled)
  const [merchantId, setMerchantId] = useState(defaultValues.merchant_id)
  const [privateKey, setPrivateKey] = useState('')
  const [platformPublicKey, setPlatformPublicKey] = useState('')
  const [privateKeyConfigured, setPrivateKeyConfigured] = useState(
    defaultValues.private_key_configured
  )
  const [publicKeyConfigured, setPublicKeyConfigured] = useState(
    defaultValues.platform_public_key_configured
  )
  const [clearPrivateKey, setClearPrivateKey] = useState(false)
  const [clearPublicKey, setClearPublicKey] = useState(false)

  useEffect(() => {
    setEnabled(defaultValues.enabled)
    setMerchantId(defaultValues.merchant_id)
    setPrivateKeyConfigured(defaultValues.private_key_configured)
    setPublicKeyConfigured(defaultValues.platform_public_key_configured)
  }, [
    defaultValues.enabled,
    defaultValues.merchant_id,
    defaultValues.private_key_configured,
    defaultValues.platform_public_key_configured,
  ])

  const saveSettings = useMutation({
    mutationFn: updateFuguiPaymentSettings,
    onSuccess: (response) => {
      if (!response.success || !response.data) {
        toast.error(response.message || t('Failed to save payment settings'))
        return
      }
      setEnabled(response.data.enabled)
      setMerchantId(response.data.merchant_id)
      setPrivateKey('')
      setPlatformPublicKey('')
      setPrivateKeyConfigured(response.data.private_key_configured)
      setPublicKeyConfigured(response.data.platform_public_key_configured)
      setClearPrivateKey(false)
      setClearPublicKey(false)
      queryClient.invalidateQueries({ queryKey: ['system-options'] })
      toast.success(t('Setting updated successfully'))
    },
    onError: () => {
      toast.error(t('Failed to save payment settings'))
    },
  })

  const handleSave = () => {
    const hasPrivateKey = clearPrivateKey
      ? false
      : Boolean(privateKey.trim()) || privateKeyConfigured
    const hasPublicKey = clearPublicKey
      ? false
      : Boolean(platformPublicKey.trim()) || publicKeyConfigured
    if (enabled && (!merchantId.trim() || !hasPrivateKey || !hasPublicKey)) {
      toast.error(
        t('Enter the merchant ID and both RSA keys before enabling payment.')
      )
      return
    }

    let privateKeyAction: 'keep' | 'replace' | 'clear' = 'keep'
    if (clearPrivateKey) privateKeyAction = 'clear'
    else if (privateKey.trim()) privateKeyAction = 'replace'

    let publicKeyAction: 'keep' | 'replace' | 'clear' = 'keep'
    if (clearPublicKey) publicKeyAction = 'clear'
    else if (platformPublicKey.trim()) publicKeyAction = 'replace'

    saveSettings.mutate({
      enabled,
      merchant_id: merchantId.trim(),
      private_key_action: privateKeyAction,
      private_key: clearPrivateKey ? '' : privateKey.trim(),
      public_key_action: publicKeyAction,
      platform_public_key: clearPublicKey ? '' : platformPublicKey.trim(),
    })
  }

  return (
    <SettingsSection
      title={t('WeChat Pay')}
      className='rounded-lg border p-4 sm:p-6'
    >
      <div className='flex items-start gap-3'>
        <Switch
          id='fugui-enabled'
          checked={enabled}
          onCheckedChange={setEnabled}
        />
        <div className='space-y-1'>
          <Label htmlFor='fugui-enabled'>{t('Enable WeChat Pay')}</Label>
          <p className='text-muted-foreground text-sm'>
            {t(
              'New WeChat recharge orders are available when this is enabled.'
            )}
          </p>
        </div>
      </div>

      <div className='grid gap-5 md:grid-cols-2'>
        <div className='space-y-2'>
          <Label htmlFor='fugui-merchant-id'>{t('Merchant ID')}</Label>
          <Input
            id='fugui-merchant-id'
            value={merchantId}
            onChange={(event) => setMerchantId(event.target.value)}
            autoComplete='off'
          />
        </div>

        <div className='space-y-2'>
          <Label htmlFor='fugui-private-key'>{t('Merchant private key')}</Label>
          <Textarea
            id='fugui-private-key'
            value={privateKey}
            onChange={(event) => setPrivateKey(event.target.value)}
            placeholder={t('Paste the RSA private key in PEM or Base64 format')}
            autoComplete='off'
            className='min-h-28 font-mono text-xs'
          />
          <p className='text-muted-foreground text-xs'>
            {privateKeyConfigured
              ? t(
                  'A merchant private key is configured. Enter a new key to replace it.'
                )
              : t('Enter a merchant private key to enable WeChat Pay.')}
          </p>
          {privateKeyConfigured && (
            <label className='flex items-center gap-2 text-sm'>
              <Checkbox
                checked={clearPrivateKey}
                onCheckedChange={(checked) => {
                  setClearPrivateKey(checked === true)
                  if (checked === true) setPrivateKey('')
                }}
              />
              {t('Clear merchant private key')}
            </label>
          )}
        </div>

        <div className='space-y-2'>
          <Label htmlFor='fugui-public-key'>{t('Platform public key')}</Label>
          <Textarea
            id='fugui-public-key'
            value={platformPublicKey}
            onChange={(event) => setPlatformPublicKey(event.target.value)}
            placeholder={t(
              'Paste the RSA platform public key in PEM or Base64 format'
            )}
            autoComplete='off'
            className='min-h-28 font-mono text-xs'
          />
          <p className='text-muted-foreground text-xs'>
            {publicKeyConfigured
              ? t(
                  'A platform public key is configured. Enter a new key to replace it.'
                )
              : t('Enter a platform public key to enable WeChat Pay.')}
          </p>
          {publicKeyConfigured && (
            <label className='flex items-center gap-2 text-sm'>
              <Checkbox
                checked={clearPublicKey}
                onCheckedChange={(checked) => {
                  setClearPublicKey(checked === true)
                  if (checked === true) setPlatformPublicKey('')
                }}
              />
              {t('Clear platform public key')}
            </label>
          )}
        </div>
      </div>

      <div className='flex justify-end'>
        <Button
          type='button'
          onClick={handleSave}
          disabled={saveSettings.isPending}
        >
          {saveSettings.isPending
            ? t('Saving...')
            : t('Save WeChat payment settings')}
        </Button>
      </div>
    </SettingsSection>
  )
}
