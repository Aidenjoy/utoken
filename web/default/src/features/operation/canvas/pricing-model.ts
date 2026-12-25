import {
  type components,
  decimal,
  positiveDecimal,
  type Mode,
  type Price,
} from './schema'

export type Channel = (typeof components)[number]
export const modeChannels: Record<Mode, Channel[]> = {
  token: [
    'input',
    'output',
    'cache_read',
    'cache_write',
    'image_input',
    'audio_input',
    'audio_output',
  ],
  second: ['output'],
  second_io: ['input', 'output'],
  video_token: ['video_without_input', 'video_with_input'],
  image: ['input', 'output'],
}

// 历史默认配置只保存单位和价格列，按服务端相同规则识别模式。
export function priceMode(row?: Price): Mode {
  if (!row) return 'token'
  if (row.mode) return row.mode
  if (row.unit === 'image') return 'image'
  if (row.unit === 'second') return row.input == null ? 'second' : 'second_io'
  return row.video_with_input != null || row.video_without_input != null
    ? 'video_token'
    : 'token'
}

// 新模式使用独立的空价格矩阵，不继承原模式的开关或单位。
export function blankPrices(mode: Mode): Price[] {
  const specs = ['480p', '720p', '1080p', '4k']
  let unit: Price['unit'] = 'million_tokens'
  if (mode === 'second' || mode === 'second_io') unit = 'second'
  if (mode === 'image') unit = 'image'
  if (mode === 'second_io') specs.push('4k-hdr')
  return (mode === 'token' || mode === 'image' ? [''] : specs).map((spec) => ({
    model: '',
    multiplier: '1',
    mode,
    spec,
    unit,
    input: null,
    output: null,
    cache_read: null,
    cache_write: null,
    image_input: null,
    audio_input: null,
    audio_output: null,
    video_with_input: null,
    video_without_input: null,
  }))
}

// 全空的分辨率不下发。零输入价与缺少输出价格必须分开处理。
export function configuredPrices(
  mode: Mode,
  rows: Price[]
): Price[] | undefined {
  const valid = rows.filter((row) =>
    modeChannels[mode].some((k) => row[k] != null && row[k] !== '')
  )
  if (!valid.length) return undefined
  for (const row of valid) {
    for (const key of modeChannels[mode]) {
      if (row[key] != null && !decimal.safeParse(row[key]).success) {
        return undefined
      }
    }
    if (mode === 'token' && !positiveDecimal.safeParse(row.input).success) {
      return undefined
    }
    if (
      mode !== 'token' &&
      mode !== 'video_token' &&
      !positiveDecimal.safeParse(row.output).success
    ) {
      return undefined
    }
    if (
      mode === 'video_token' &&
      ![row.video_with_input, row.video_without_input].some(
        (x) => positiveDecimal.safeParse(x).success
      )
    ) {
      return undefined
    }
  }
  return valid
}
