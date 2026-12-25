import { useTranslation } from 'react-i18next'

import type { Permissions } from './permissions'
import { modes } from './schema'

// 日志须保留八位精度和负号。空字段不按零处理。
export function amount(v?: string | null) {
  return v == null || v === '' ? '—' : `¥${v}`
}

export function useChannels() {
  const { t } = useTranslation()
  return {
    input: t('Input'),
    output: t('Output'),
    cache_read: t('Cache read'),
    cache_write: t('Cache write'),
    video_with_input: t('With video input'),
    video_without_input: t('Without video input'),
    image_input: t('Image input'),
    audio_input: t('Audio input'),
    audio_output: t('Audio output'),
  }
}

export function useModeLabels(data: Permissions) {
  const { t, i18n } = useTranslation()
  const labels = {
    token: t('Per token'),
    second: t('Seconds by resolution'),
    second_io: t('Input/output seconds by resolution'),
    video_token: t('Tokens by resolution'),
    image: t('Input/output images'),
  }
  // 计费模式代号固定，字典可修改中文展示名，但不能引入没有计费实现的第六种模式。
  const entries = data.dictionaries?.find(
    (d) => d.type === 'Pricing Mode'
  )?.items
  if (i18n.language.startsWith('zh') && entries) {
    modes.forEach((mode, i) => {
      const configured = entries.find((item) => item.id === `dict_3_${i + 1}`)
      if (configured) labels[mode] = configured.value
    })
  }
  return labels
}
