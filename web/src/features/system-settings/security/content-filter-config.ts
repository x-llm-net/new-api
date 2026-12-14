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
import { z } from 'zod'

const userIdsSchema = z.array(z.number().int().positive()).max(10000)

export const contentFilterSchema = z.object({
  enabled: z.boolean(),
  mode: z.enum(['block', 'observe']),
  user_ids: userIdsSchema.nullable(),
  all_channels: z.boolean(),
  channel_ids: z.array(z.number().int().positive()).max(10000),
  all_models: z.boolean(),
  model_families: z.array(z.enum(['gpt', 'claude', 'gemini'])),
  models: z.array(z.string().trim().min(1).max(256)).max(10000),
  rules: z
    .array(
      z.object({
        id: z.string().min(1).max(64),
        text: z.string().trim().min(1).max(512),
        enabled: z.boolean(),
        mode: z.enum(['substring', 'word']),
      })
    )
    .max(5000),
})

export type ContentFilterConfig = z.infer<typeof contentFilterSchema>
export type ContentFilterRule = ContentFilterConfig['rules'][number]

export function defaultContentFilter(): ContentFilterConfig {
  return {
    enabled: false,
    mode: 'block',
    user_ids: null,
    all_channels: false,
    channel_ids: [],
    all_models: false,
    model_families: ['gpt', 'claude'],
    models: [],
    rules: [],
  }
}

export function parseContentFilter(raw: string): ContentFilterConfig {
  return raw
    ? contentFilterSchema.parse({ user_ids: null, ...JSON.parse(raw) })
    : defaultContentFilter()
}

export function parseContentFilterUserIds(text: string): number[] | null {
  const parts = text
    .trim()
    .split(/[\s,，]+/)
    .filter(Boolean)
  if (!parts.every((part) => /^\d+$/.test(part))) return null
  const result = userIdsSchema.safeParse([...new Set(parts.map(Number))])
  return result.success ? result.data : null
}

export function mergeContentFilterRules(
  text: string,
  rules: ContentFilterRule[]
): ContentFilterRule[] {
  const existing = new Map(rules.map((rule) => [rule.text.toLowerCase(), rule]))
  const seen = new Set<string>()
  const result: ContentFilterRule[] = []
  for (const line of text.replace(/^\uFEFF/, '').split(/\r?\n/)) {
    const word = line.trim()
    const key = word.toLowerCase()
    if (!word || seen.has(key)) continue
    seen.add(key)
    result.push(
      existing.get(key) ?? {
        id: crypto.randomUUID(),
        text: word,
        enabled: true,
        mode: 'substring',
      }
    )
  }
  return contentFilterSchema.shape.rules.parse(result)
}
