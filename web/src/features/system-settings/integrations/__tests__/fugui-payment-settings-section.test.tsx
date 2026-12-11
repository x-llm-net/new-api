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

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { FuguiPaymentSettingsSection } from '../fugui-payment-settings-section'

test('saving replacement merchant keys clears the credential inputs after success', async () => {
  const put = vi.spyOn(api, 'put').mockResolvedValue({
    data: {
      success: true,
      data: {
        enabled: true,
        merchant_id: '12345',
        private_key_configured: true,
        platform_public_key_configured: true,
      },
    },
  })
  const client = new QueryClient({ defaultOptions: { mutations: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <FuguiPaymentSettingsSection
        defaultValues={{
          enabled: true,
          merchant_id: '12345',
          private_key_configured: true,
          platform_public_key_configured: true,
        }}
      />
    </QueryClientProvider>
  )
  fireEvent.change(screen.getByLabelText('Merchant private key'), {
    target: { value: 'replacement-private-key' },
  })
  fireEvent.change(screen.getByLabelText('Platform public key'), {
    target: { value: 'replacement-platform-key' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Save WeChat payment settings' }))
  await waitFor(() =>
    expect(put).toHaveBeenCalledWith('/api/option/fugui-payment', {
      enabled: true,
      merchant_id: '12345',
      private_key_action: 'replace',
      private_key: 'replacement-private-key',
      public_key_action: 'replace',
      platform_public_key: 'replacement-platform-key',
    })
  )
  await waitFor(() => expect(screen.getByLabelText('Merchant private key')).toHaveValue(''))
  expect(screen.getByLabelText('Platform public key')).toHaveValue('')
  client.clear()
})

test('failed merchant settings save retains the entered keys for retry', async () => {
  vi.spyOn(api, 'put').mockRejectedValue(new Error('network failure'))
  const client = new QueryClient({ defaultOptions: { mutations: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <FuguiPaymentSettingsSection
        defaultValues={{
          enabled: false,
          merchant_id: '',
          private_key_configured: false,
          platform_public_key_configured: false,
        }}
      />
    </QueryClientProvider>
  )
  fireEvent.change(screen.getByLabelText('Merchant private key'), {
    target: { value: 'replacement-key' },
  })
  fireEvent.click(
    screen.getByRole('button', { name: 'Save WeChat payment settings' })
  )
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: 'Save WeChat payment settings' })
    ).toBeEnabled()
  )
  expect(screen.getByLabelText('Merchant private key')).toHaveValue('replacement-key')
  client.clear()
})

test('shows setup guidance when payment keys are not configured', () => {
  const client = new QueryClient()
  render(
    <QueryClientProvider client={client}>
      <FuguiPaymentSettingsSection
        defaultValues={{
          enabled: false,
          merchant_id: '',
          private_key_configured: false,
          platform_public_key_configured: false,
        }}
      />
    </QueryClientProvider>
  )

  expect(
    screen.getByText('Enter a merchant private key to enable WeChat Pay.')
  ).toBeInTheDocument()
  expect(
    screen.getByText('Enter a platform public key to enable WeChat Pay.')
  ).toBeInTheDocument()
  client.clear()
})
