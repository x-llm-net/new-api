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
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { beforeEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import {
  defaultContentFilter,
  mergeContentFilterRules,
  parseContentFilter,
} from '../content-filter-config'
import { ContentFilterSection } from '../content-filter-section'

function Fixture() {
  const [container, setContainer] = useState<HTMLDivElement | null>(null)
  return (
    <>
      <div ref={setContainer} />
      <SettingsPageProvider actionsContainer={container}>
        <ContentFilterSection raw={JSON.stringify(defaultContentFilter())} />
      </SettingsPageProvider>
    </>
  )
}

async function renderFilter() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  const router = createRouter({
    routeTree: createRootRoute({ component: Fixture }),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return screen.findByRole('textbox', { name: 'Blocked keywords' })
}

beforeEach(() => {
  vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: {
      success: true,
      data: String(url).includes('ratio_sync')
        ? [{ id: 87, name: 'Fixture channel', status: 1 }]
        : { version: '', scanned: 0, blocked: 0, observed: 0, hits: [] },
    },
  }))
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
  vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: { matched: true, rule_id: 'fixture', version: 'preview' },
    },
  })
})

test('imported BOM and duplicate words preserve disabled rules and match mode', () => {
  const rules = [
    { id: 'existing', text: 'Example', enabled: false, mode: 'word' as const },
  ]
  const merged = mergeContentFilterRules(
    '\uFEFFexample\r\nEXAMPLE\nsecond\n',
    rules
  )
  expect(merged).toHaveLength(2)
  expect(merged[0]).toEqual(rules[0])
  expect(merged[1]).toMatchObject({
    text: 'second',
    enabled: true,
    mode: 'substring',
  })
})

test('default configuration is disabled and selects GPT and Claude only', () => {
  expect(parseContentFilter('')).toMatchObject({
    enabled: false,
    all_channels: false,
    model_families: ['gpt', 'claude'],
  })
  expect(() => parseContentFilter('{invalid')).toThrow()
  const legacy = { ...defaultContentFilter(), user_ids: undefined }
  expect(parseContentFilter(JSON.stringify(legacy)).user_ids).toBeNull()
})

test('saving the user scope preserves the channel and model selections', async () => {
  await renderFilter()
  const user = userEvent.setup()
  await user.click(screen.getByRole('switch', { name: 'Apply to all users' }))
  const ids = screen.getByRole('textbox', { name: 'User IDs' })
  fireEvent.change(ids, { target: { value: '42, 42, 87' } })
  await user.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() => expect(api.put).toHaveBeenCalledTimes(1))
  const request = vi.mocked(api.put).mock.calls[0][1] as { value: string }
  expect(JSON.parse(request.value)).toMatchObject({
    user_ids: [42, 87],
    all_channels: false,
    model_families: ['gpt', 'claude'],
  })
})

test('restricting users with an empty list saves zero matches and invalid IDs cannot be saved', async () => {
  await renderFilter()
  const user = userEvent.setup()
  await user.click(screen.getByRole('switch', { name: 'Apply to all users' }))
  const ids = screen.getByRole('textbox', { name: 'User IDs' })
  const save = screen.getByRole('button', { name: 'Save Changes' })
  fireEvent.change(ids, { target: { value: '-1' } })
  expect(ids).toHaveAttribute('aria-invalid', 'true')
  expect(save).toBeDisabled()
  expect(api.put).not.toHaveBeenCalled()
  fireEvent.change(ids, { target: { value: '' } })
  await user.click(save)
  await waitFor(() => expect(api.put).toHaveBeenCalledTimes(1))
  const request = vi.mocked(api.put).mock.calls[0][1] as { value: string }
  expect(JSON.parse(request.value).user_ids).toEqual([])
})

test('saving keywords sends one atomic configuration and preserves model exclusions', async () => {
  const input = await renderFilter()
  fireEvent.change(input, {
    target: { value: 'neutral-fixture\nneutral-fixture\nsecond' },
  })
  fireEvent.blur(input)
  fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() => expect(api.put).toHaveBeenCalledTimes(1))
  const request = vi.mocked(api.put).mock.calls[0][1] as {
    key: string
    value: string
  }
  expect(request.key).toBe('ContentFilter')
  expect(JSON.parse(request.value)).toMatchObject({
    enabled: false,
    model_families: ['gpt', 'claude'],
    rules: [{ text: 'neutral-fixture' }, { text: 'second' }],
  })
})

test('an oversized keyword shows an error and disables save instead of saving the previous list', async () => {
  const input = await renderFilter()
  fireEvent.change(input, { target: { value: 'a'.repeat(513) } })
  expect(await screen.findByRole('alert')).toHaveTextContent('512')
  expect(screen.getByRole('button', { name: 'Save Changes' })).toBeDisabled()
  expect(input).toHaveAttribute('aria-invalid', 'true')
  expect(api.put).not.toHaveBeenCalled()
})

test('the all-channels switch hides the channel selector and saving retains it', async () => {
  await renderFilter()
  const user = userEvent.setup()
  expect(screen.getByText('Selected channels')).toBeInTheDocument()
  await user.click(
    screen.getByRole('switch', { name: 'Apply to all channels' })
  )
  expect(screen.queryByText('Selected channels')).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() => expect(api.put).toHaveBeenCalled())
  const request = vi.mocked(api.put).mock.calls[0][1] as { value: string }
  expect(JSON.parse(request.value).all_channels).toBe(true)
})

test('keyword preview sends the unsaved draft and shows a matched rule', async () => {
  const input = await renderFilter()
  fireEvent.change(input, { target: { value: 'neutral-fixture' } })
  fireEvent.blur(input)
  fireEvent.change(screen.getByRole('textbox', { name: 'Keyword preview' }), {
    target: { value: 'neutral-fixture' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Check draft keywords' }))
  await waitFor(() =>
    expect(screen.getByRole('status')).toHaveTextContent('fixture')
  )
  expect(api.post).toHaveBeenCalledWith(
    '/api/option/content_filter/preview',
    expect.objectContaining({
      text: 'neutral-fixture',
      config: expect.objectContaining({
        rules: [expect.objectContaining({ text: 'neutral-fixture' })],
      }),
    })
  )
  expect(api.put).not.toHaveBeenCalled()
})
