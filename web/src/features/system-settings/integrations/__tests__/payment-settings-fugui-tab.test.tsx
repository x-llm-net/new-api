
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { expect, test } from 'vitest'

import { PaymentSettingsSection } from '../payment-settings-section'

test('selecting WeChat Pay opens its merchant settings in the gateway tabs', async () => {
  const client = new QueryClient()
  render(
    <QueryClientProvider client={client}>
      <PaymentSettingsSection
              defaultValues={{
                PayAddress: '',
                EpayId: '',
                EpayKey: '',
                Price: 7,
                MinTopUp: 1,
                CustomCallbackAddress: '',
                PayMethods: '[]',
                AmountOptions: '[]',
                AmountDiscount: '{}',
                StripeApiSecret: '',
                StripeWebhookSecret: '',
                StripePriceId: '',
                StripeUnitPrice: 8,
                StripeMinTopUp: 1,
                StripePromotionCodesEnabled: false,
                CreemApiKey: '',
                CreemWebhookSecret: '',
                CreemTestMode: false,
                CreemProducts: '[]',
              }}
              waffoDefaultValues={{
                WaffoEnabled: false,
                WaffoApiKey: '',
                WaffoPrivateKey: '',
                WaffoPublicCert: '',
                WaffoSandboxPublicCert: '',
                WaffoSandboxApiKey: '',
                WaffoSandboxPrivateKey: '',
                WaffoSandbox: false,
                WaffoMerchantId: '',
                WaffoCurrency: 'USD',
                WaffoUnitPrice: 1,
                WaffoMinTopUp: 1,
                WaffoNotifyUrl: '',
                WaffoReturnUrl: '',
                WaffoPayMethods: '[]',
              }}
              waffoPancakeDefaultValues={{
                WaffoPancakeMerchantID: '',
                WaffoPancakePrivateKey: '',
                WaffoPancakeReturnURL: '',
              }}
              complianceDefaults={{
                confirmed: true,
                termsVersion: 'v1',
                confirmedAt: 0,
                confirmedBy: 1,
              }}
              fuguiDefaultValues={{
                enabled: false,
                merchant_id: '',
                private_key_configured: false,
                platform_public_key_configured: false,
              }}
      />
    </QueryClientProvider>
  )
  const tab = screen.getByRole('tab', { name: 'WeChat Pay' })
  fireEvent.click(tab)
  expect(tab).toHaveAttribute('aria-selected', 'true')
  expect(await screen.findByLabelText('Merchant ID')).toBeVisible()
  client.clear()
})
