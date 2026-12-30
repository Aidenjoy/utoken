import { t } from 'i18next'
import { useTranslation } from 'react-i18next'

import type { Permissions } from './permissions'
import { modes } from './schema'

// 权限名称按显示时的语言解析，角色、菜单和审计共用服务端的原始标识。
const permissionLabels: Record<string, () => string> = {
  benefits: () => t('View gift and support settings'),
  'benefits.write': () => t('Edit gift and support settings'),
  products: () => t('View point packs and membership plans'),
  'products.write': () => t('Edit point packs and membership plans'),
  pricing: () => t('View model pricing'),
  'pricing.write': () => t('Edit model pricing'),
  usage: () => t('View usage logs'),
  accounts: () => t('View user point balances'),
  members: () => t('View members'),
  'members.write': () => t('Buy or upgrade memberships for users'),
  shop: () => t('View store customers'),
  'shop.write': () => t('Buy point packs for users'),
  users: () => t('View users'),
  'users.write': () => t('Manage users'),
  access: () => t('View roles, menus and dictionaries'),
  'access.write': () => t('Manage roles, menus and dictionaries'),
}

export function permissionLabel(permission: string) {
  return Object.hasOwn(permissionLabels, permission)
    ? permissionLabels[permission]()
    : permission
}

// 只翻译系统内置类型，自定义类型始终沿用管理员输入的内容。
export function dictionaryTypeLabel(type: string) {
  switch (type) {
    case 'Model Tag':
      return t('Model tags')
    case 'Billing Method':
      return t('Billing method')
    case 'Pricing Mode':
      return t('Pricing mode')
    case 'Arrival Source':
      return t('Credit source')
    case 'Consume Source':
      return t('Consumption source')
    case 'Expire Source':
      return t('Expiry source')
    default:
      return type
  }
}

// 日志须保留八位精度和负号。空字段不按零处理。
export function amount(v?: string | null) {
  return v == null || v === '' ? '—' : `¥${v}`
}

// 直接展示结算快照的差额，不能从实付或未扣尾差推算历史数据。
export function settlementDelta(value?: string | null): string {
  if (!value) return '—'
  const magnitude = value.replace(/^[+-]/, '')
  if (!/[1-9]/.test(magnitude)) return amount(magnitude)
  const sign = value.startsWith('-') ? '-' : '+'
  return sign + amount(magnitude)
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
