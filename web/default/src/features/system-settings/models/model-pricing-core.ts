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
import * as z from 'zod'

import { combineBillingExpr } from '@/features/pricing/lib/billing-expr'

import { safeJsonParse } from '../utils/json-parser'
import { formatDisplayPrice } from './pricing-format'

export const createModelPricingSchema = (t: (key: string) => string) =>
  z.object({
    name: z.string().min(1, t('Model name is required')),
    price: z.string().optional(),
    ratio: z.string().optional(),
    cacheRatio: z.string().optional(),
    createCacheRatio: z.string().optional(),
    completionRatio: z.string().optional(),
    imageRatio: z.string().optional(),
    audioRatio: z.string().optional(),
    audioCompletionRatio: z.string().optional(),
  })

export type ModelPricingFormValues = z.infer<
  ReturnType<typeof createModelPricingSchema>
>

export type PricingMode =
  | 'per-token'
  | 'per-request'
  | 'tiered_expr'
  | 'wan'
  | 'happywan'
  | 'seedance'
  | 'seedream'

// wan：4 档分辨率各一个每秒单价（与按次 ModelPrice 同量纲），不区分是否含视频输入。
// 某档不填 = 该分辨率不支持；编辑器以字符串持有输入，序列化为后端扁平 {res: price} JSON。
export const WAN_RESOLUTIONS = ['480p', '720p', '1080p', '4k'] as const
export type WanResolution = (typeof WAN_RESOLUTIONS)[number]

export type WanPriceForm = Record<WanResolution, string>

export const emptyWanPrices = (): WanPriceForm =>
  WAN_RESOLUTIONS.reduce((acc, res) => {
    acc[res] = ''
    return acc
  }, {} as WanPriceForm)

// parseWanConfig / serializeWanConfig 在编辑器的按分辨率字符串表单与
// 后端 billing_setting.wan_config[model] 存储的 JSON 之间双向映射。
export function parseWanConfig(raw?: string): WanPriceForm {
  const form = emptyWanPrices()
  const parsed = safeJsonParse<Record<string, number>>(raw, {
    fallback: {},
    silent: true,
  })
  for (const res of WAN_RESOLUTIONS) {
    const price = parsed?.[res]
    if (price !== undefined && price !== null) {
      form[res] = String(price)
    }
  }
  return form
}

export function serializeWanConfig(form: WanPriceForm): string {
  const out: Record<string, number> = {}
  for (const res of WAN_RESOLUTIONS) {
    const price = toNumberOrNull(form[res])
    if (price === null || price <= 0) continue
    out[res] = price
  }
  return Object.keys(out).length > 0 ? JSON.stringify(out) : ''
}

// happywan：5 档分辨率（含 4K HDR）各一对输入/输出每秒单价（与按次 ModelPrice 同量纲）。
// 输出单价 > 0 该档才生效（= 该分辨率支持）；输入单价允许为 0（不计输入时长）。
// 编辑器以字符串持有输入，序列化为后端 {res: {input, output}} JSON。
export const HAPPYWAN_RESOLUTIONS = [
  '480p',
  '720p',
  '1080p',
  '4k',
  '4k-hdr',
] as const
export type HappyWanResolution = (typeof HAPPYWAN_RESOLUTIONS)[number]

export type HappyWanPriceForm = Record<
  HappyWanResolution,
  { input: string; output: string }
>

export const emptyHappyWanPrices = (): HappyWanPriceForm =>
  HAPPYWAN_RESOLUTIONS.reduce((acc, res) => {
    acc[res] = { input: '', output: '' }
    return acc
  }, {} as HappyWanPriceForm)

// parseHappyWanConfig / serializeHappyWanConfig 在编辑器的按分辨率字符串表单与
// 后端 billing_setting.happywan_config[model] 存储的 JSON 之间双向映射。
export function parseHappyWanConfig(raw?: string): HappyWanPriceForm {
  const form = emptyHappyWanPrices()
  const parsed = safeJsonParse<
    Record<string, { input?: number; output?: number }>
  >(raw, { fallback: {}, silent: true })
  for (const res of HAPPYWAN_RESOLUTIONS) {
    const tier = parsed?.[res]
    if (!tier) continue
    form[res] = {
      input:
        tier.input !== undefined && tier.input !== null
          ? String(tier.input)
          : '',
      output:
        tier.output !== undefined && tier.output !== null
          ? String(tier.output)
          : '',
    }
  }
  return form
}

export function serializeHappyWanConfig(form: HappyWanPriceForm): string {
  const out: Record<string, { input: number; output: number }> = {}
  for (const res of HAPPYWAN_RESOLUTIONS) {
    const output = toNumberOrNull(form[res]?.output)
    if (output === null || output <= 0) continue
    const input = toNumberOrNull(form[res]?.input)
    out[res] = { input: input !== null && input > 0 ? input : 0, output }
  }
  return Object.keys(out).length > 0 ? JSON.stringify(out) : ''
}

// seedance：4 档分辨率×（含/不含视频输入）共 8 个单价（元/百万 token）。
// 编辑器以字符串持有输入，序列化为后端 {with_video, without_video} 结构。
export const SEEDANCE_RESOLUTIONS = ['480p', '720p', '1080p', '4k'] as const
export type SeedanceResolution = (typeof SEEDANCE_RESOLUTIONS)[number]

export type SeedancePriceForm = Record<
  SeedanceResolution,
  { withVideo: string; withoutVideo: string }
>

// seedream：输入图单价 / 输出图单价（单位跟随系统币种，与按次 ModelPrice 同量纲）。
export type SeedreamPriceForm = {
  inputImagePrice: string
  outputImagePrice: string
}

export const emptySeedancePrices = (): SeedancePriceForm =>
  SEEDANCE_RESOLUTIONS.reduce((acc, res) => {
    acc[res] = { withVideo: '', withoutVideo: '' }
    return acc
  }, {} as SeedancePriceForm)

export const emptySeedreamPrices = (): SeedreamPriceForm => ({
  inputImagePrice: '',
  outputImagePrice: '',
})

export type LaneKey =
  | 'completion'
  | 'cache'
  | 'createCache'
  | 'image'
  | 'audioInput'
  | 'audioOutput'

export type ModelRatioData = {
  name: string
  price?: string
  ratio?: string
  cacheRatio?: string
  createCacheRatio?: string
  completionRatio?: string
  imageRatio?: string
  audioRatio?: string
  audioCompletionRatio?: string
  billingMode?: PricingMode
  billingExpr?: string
  requestRuleExpr?: string
  // wan/happywan/seedance/seedream 每模型配置的原始 JSON 字符串（对应
  // billing_setting.wan_config[model] / happywan_config[model] /
  // seedance_config[model] / seedream_config[model] 的值）。
  wanConfig?: string
  happyWanConfig?: string
  seedanceConfig?: string
  seedreamConfig?: string
}

export type PreviewRow = {
  key: string
  label: string
  value: string
  multiline?: boolean
}

export const numericDraftRegex = /^(\d+(\.\d*)?|\.\d*)?$/

export const EMPTY_LANE_PRICES: Record<LaneKey, string> = {
  completion: '',
  cache: '',
  createCache: '',
  image: '',
  audioInput: '',
  audioOutput: '',
}

export const EMPTY_LANE_ENABLED: Record<LaneKey, boolean> = {
  completion: false,
  cache: false,
  createCache: false,
  image: false,
  audioInput: false,
  audioOutput: false,
}

export const ratioFieldByLane: Record<LaneKey, keyof ModelPricingFormValues> = {
  completion: 'completionRatio',
  cache: 'cacheRatio',
  createCache: 'createCacheRatio',
  image: 'imageRatio',
  audioInput: 'audioRatio',
  audioOutput: 'audioCompletionRatio',
}

export const laneConfigs: Array<{
  key: LaneKey
  titleKey: string
  descriptionKey: string
  placeholder: string
}> = [
  {
    key: 'completion',
    titleKey: 'Completion price',
    descriptionKey: 'Output token price for generated tokens.',
    placeholder: '15',
  },
  {
    key: 'cache',
    titleKey: 'Cache read price',
    descriptionKey: 'Token price for cache reads.',
    placeholder: '0.3',
  },
  {
    key: 'createCache',
    titleKey: 'Cache write price',
    descriptionKey: 'Token price for creating cache entries.',
    placeholder: '3.75',
  },
  {
    key: 'image',
    titleKey: 'Image input price',
    descriptionKey: 'Token price for image input.',
    placeholder: '2.5',
  },
  {
    key: 'audioInput',
    titleKey: 'Audio input price',
    descriptionKey: 'Token price for audio input.',
    placeholder: '3.81',
  },
  {
    key: 'audioOutput',
    titleKey: 'Audio output price',
    descriptionKey: 'Token price for audio output.',
    placeholder: '15.11',
  },
]

export function hasValue(value: unknown): boolean {
  return (
    value !== '' && value !== null && value !== undefined && value !== false
  )
}

export function toNumberOrNull(value: unknown): number | null {
  if (!hasValue(value) && value !== 0) return null
  const num = Number(value)
  return Number.isFinite(num) ? num : null
}

function ratioToBasePrice(ratio: unknown): string {
  const num = toNumberOrNull(ratio)
  if (num === null) return ''
  return formatDisplayPrice(num * 2)
}

function deriveLanePrice(
  ratio: unknown,
  denominator: unknown,
  fallback = ''
): string {
  const ratioNumber = toNumberOrNull(ratio)
  const denominatorNumber = toNumberOrNull(denominator)
  if (ratioNumber === null || denominatorNumber === null) return fallback
  return formatDisplayPrice(ratioNumber * denominatorNumber)
}

// parseSeedanceConfig / serializeSeedanceConfig 在编辑器的按分辨率字符串表单与
// 后端 billing_setting.seedance_config[model] 存储的 JSON 之间双向映射。
export function parseSeedanceConfig(raw?: string): SeedancePriceForm {
  const form = emptySeedancePrices()
  const parsed = safeJsonParse<
    Record<string, { with_video?: number; without_video?: number }>
  >(raw, { fallback: {}, silent: true })
  for (const res of SEEDANCE_RESOLUTIONS) {
    const tier = parsed?.[res]
    if (!tier) continue
    form[res] = {
      withVideo: tier.with_video !== undefined ? String(tier.with_video) : '',
      withoutVideo:
        tier.without_video !== undefined ? String(tier.without_video) : '',
    }
  }
  return form
}

export function serializeSeedanceConfig(form: SeedancePriceForm): string {
  const out: Record<string, { with_video: number; without_video: number }> = {}
  for (const res of SEEDANCE_RESOLUTIONS) {
    const withVideo = toNumberOrNull(form[res]?.withVideo)
    const withoutVideo = toNumberOrNull(form[res]?.withoutVideo)
    if (withVideo === null && withoutVideo === null) continue
    out[res] = { with_video: withVideo ?? 0, without_video: withoutVideo ?? 0 }
  }
  return Object.keys(out).length > 0 ? JSON.stringify(out) : ''
}

// parseSeedreamConfig / serializeSeedreamConfig 同理映射 seedream 的两个单价。
export function parseSeedreamConfig(raw?: string): SeedreamPriceForm {
  const parsed = safeJsonParse<{
    input_image_price?: number
    output_image_price?: number
  }>(raw, { fallback: {}, silent: true })
  return {
    inputImagePrice:
      parsed?.input_image_price !== undefined
        ? String(parsed.input_image_price)
        : '',
    outputImagePrice:
      parsed?.output_image_price !== undefined
        ? String(parsed.output_image_price)
        : '',
  }
}

export function serializeSeedreamConfig(form: SeedreamPriceForm): string {
  const inputImagePrice = toNumberOrNull(form.inputImagePrice)
  const outputImagePrice = toNumberOrNull(form.outputImagePrice)
  if (inputImagePrice === null && outputImagePrice === null) return ''
  return JSON.stringify({
    input_image_price: inputImagePrice ?? 0,
    output_image_price: outputImagePrice ?? 0,
  })
}

export function createInitialLaneState(data?: ModelRatioData | null) {
  if (!data) {
    return {
      promptPrice: '',
      prices: { ...EMPTY_LANE_PRICES },
      enabled: { ...EMPTY_LANE_ENABLED },
    }
  }

  const promptPrice = ratioToBasePrice(data.ratio)
  const audioInputPrice = deriveLanePrice(data.audioRatio, promptPrice)
  const prices: Record<LaneKey, string> = {
    completion: deriveLanePrice(data.completionRatio, promptPrice),
    cache: deriveLanePrice(data.cacheRatio, promptPrice),
    createCache: deriveLanePrice(data.createCacheRatio, promptPrice),
    image: deriveLanePrice(data.imageRatio, promptPrice),
    audioInput: audioInputPrice,
    audioOutput: deriveLanePrice(data.audioCompletionRatio, audioInputPrice),
  }

  return {
    promptPrice,
    prices,
    enabled: {
      completion: hasValue(data.completionRatio),
      cache: hasValue(data.cacheRatio),
      createCache: hasValue(data.createCacheRatio),
      image: hasValue(data.imageRatio),
      audioInput: hasValue(data.audioRatio),
      audioOutput: hasValue(data.audioCompletionRatio),
    },
  }
}

export function buildPreviewRows(
  values: ModelPricingFormValues,
  mode: PricingMode,
  billingExpr: string,
  requestRuleExpr: string,
  promptPrice: string,
  lanePrices: Record<LaneKey, string>,
  laneEnabled: Record<LaneKey, boolean>,
  seedancePrices: SeedancePriceForm,
  seedreamPrices: SeedreamPriceForm,
  wanPrices: WanPriceForm,
  happyWanPrices: HappyWanPriceForm,
  t: (key: string) => string
): PreviewRow[] {
  if (mode === 'wan') {
    const rows: PreviewRow[] = [
      { key: 'mode', label: 'BillingMode', value: 'wan' },
    ]
    for (const res of WAN_RESOLUTIONS) {
      const price = wanPrices[res]
      rows.push({
        key: res,
        label: res,
        value: price ? `$${price} / ${t('second')}` : t('Not supported'),
      })
    }
    return rows
  }

  if (mode === 'happywan') {
    const rows: PreviewRow[] = [
      { key: 'mode', label: 'BillingMode', value: 'happywan' },
    ]
    for (const res of HAPPYWAN_RESOLUTIONS) {
      const { input, output } = happyWanPrices[res]
      rows.push({
        key: res,
        label: res,
        value: output
          ? `${t('Input')} $${input || '0'} · ${t('Output')} $${output} / ${t('second')}`
          : t('Not supported'),
      })
    }
    return rows
  }

  if (mode === 'seedream') {
    return [
      { key: 'mode', label: 'BillingMode', value: 'seedream' },
      {
        key: 'inputImage',
        label: t('Input image price'),
        value: seedreamPrices.inputImagePrice
          ? `$${seedreamPrices.inputImagePrice}`
          : t('Empty'),
      },
      {
        key: 'outputImage',
        label: t('Output image price'),
        value: seedreamPrices.outputImagePrice
          ? `$${seedreamPrices.outputImagePrice}`
          : t('Empty'),
      },
    ]
  }

  if (mode === 'seedance') {
    const rows: PreviewRow[] = [
      { key: 'mode', label: 'BillingMode', value: 'seedance' },
    ]
    for (const res of SEEDANCE_RESOLUTIONS) {
      const { withVideo, withoutVideo } = seedancePrices[res]
      rows.push({
        key: res,
        label: res,
        value:
          withVideo || withoutVideo
            ? `${t('With video input')} $${withVideo || '0'} · ${t('Without video input')} $${withoutVideo || '0'}`
            : t('Empty'),
      })
    }
    return rows
  }

  if (mode === 'tiered_expr') {
    const effectiveExpr = combineBillingExpr(billingExpr, requestRuleExpr)
    return [
      { key: 'mode', label: 'BillingMode', value: 'tiered_expr' },
      {
        key: 'expr',
        label: t('Expression'),
        value: effectiveExpr || t('Empty'),
        multiline: true,
      },
    ]
  }

  if (mode === 'per-request') {
    return [
      {
        key: 'price',
        label: 'ModelPrice',
        value: values.price || t('Empty'),
      },
    ]
  }

  return [
    {
      key: 'inputPrice',
      label: t('Input price'),
      value: promptPrice ? `$${promptPrice}` : t('Empty'),
    },
    {
      key: 'completion',
      label: t('Completion price'),
      value:
        laneEnabled.completion && lanePrices.completion
          ? `$${lanePrices.completion}`
          : t('Empty'),
    },
    {
      key: 'cache',
      label: t('Cache read price'),
      value:
        laneEnabled.cache && lanePrices.cache
          ? `$${lanePrices.cache}`
          : t('Empty'),
    },
    {
      key: 'createCache',
      label: t('Cache write price'),
      value:
        laneEnabled.createCache && lanePrices.createCache
          ? `$${lanePrices.createCache}`
          : t('Empty'),
    },
    {
      key: 'image',
      label: t('Image input price'),
      value:
        laneEnabled.image && lanePrices.image
          ? `$${lanePrices.image}`
          : t('Empty'),
    },
    {
      key: 'audio',
      label: t('Audio input price'),
      value:
        laneEnabled.audioInput && lanePrices.audioInput
          ? `$${lanePrices.audioInput}`
          : t('Empty'),
    },
    {
      key: 'audioCompletion',
      label: t('Audio output price'),
      value:
        laneEnabled.audioOutput && lanePrices.audioOutput
          ? `$${lanePrices.audioOutput}`
          : t('Empty'),
    },
  ]
}
