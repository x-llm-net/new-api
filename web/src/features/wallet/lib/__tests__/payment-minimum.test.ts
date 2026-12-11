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
import { describe, expect, test } from 'vitest'

import type { TopupInfo } from '../../types'
import { getMinTopupAmount } from '../payment'

describe('Fugui topup minimum', () => {
  test('uses the Fugui minimum when it is the only enabled online gateway', () => {
    const topupInfo: TopupInfo = {
      enable_online_topup: false,
      enable_stripe_topup: false,
      enable_fugui_topup: true,
      pay_methods: [{ name: 'WeChat Pay', type: 'fugui_wxpay' }],
      min_topup: 1,
      fugui_min_topup: 25,
      stripe_min_topup: 1,
      amount_options: [],
      discount: {},
    }

    expect(getMinTopupAmount(topupInfo)).toBe(25)
  })
})
