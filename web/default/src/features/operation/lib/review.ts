import { t } from 'i18next'

import { timeZoneLabel } from '@/lib/time-zone'

import type { Fields, Row, Usernames } from './api'
import { options } from './schema'

// 用于展示的原值和操作对象与写入参数分开，避免把选中行一并提交。
export type OperationReview = {
  action: string
  body: Row
  previous?: Row
  proposal?: Fields | null
  code?: string
}
export type ReviewAction = (
  action: string,
  body: Row,
  context?: Pick<OperationReview, 'previous' | 'proposal' | 'code'>
) => void

export function changedKeys(previous: Row, next: Row) {
  return Object.keys(next).filter((key) => {
    const a = previous[key]
    const b = next[key]
    if (Array.isArray(a) && Array.isArray(b)) {
      return a.length !== b.length || a.some((value, i) => value !== b[i])
    }
    return a !== b
  })
}

// 只有这些字段存储本地用户编号，订单、活动和流水等编号不参与映射。
export const userFields = new Set([
  'UserID',
  'user_id',
  'CreateBy',
  'UpdateBy',
  'ActorID',
  'InviterID',
])

// 仅解析标识字段，已经是用户名的值（包括纯数字用户名）不再二次转换。
export function operationUsername(id: unknown, names?: Usernames): string {
  if (id == null || id === '') return '—'
  if (id === 'system' || id === 0 || id === '0') return t('System')
  const key = String(id)
  if (!/^\d+$/.test(key)) return key
  return names?.[key] || t('Unknown user')
}

// 账号列使用业务名称，其他列保留各自的编号语义。
export function fieldLabel(key: string, kind?: unknown) {
  if (['UserID', 'user_id', 'Username', 'username'].includes(key)) {
    return t('Username')
  }
  if (key === 'Users') return t('Selected users')
  if (key === 'Tiers' && kind === 'streak') return t('Streak rewards by day')
  if (key === 'Enabled') return t('Status')
  if (key === 'Categories') return t('Enabled categories')
  return t(`Ops ${key}`, { defaultValue: key })
}

// 只转换已知事件和风控结果，用户填写的说明和第三方标识原样保留。
const recordLabels: Record<string, Record<string, () => string>> = {
  Kind: {
    USER_LOGIN: () => t('Sign in'),
    USER_CHECK_IN: () => t('Ops checkin'),
    IMAGE_GENERATION_SUCCESS: () => t('Image generation finished'),
    VIDEO_GENERATION_SUCCESS: () => t('Video generation finished'),
    CANVAS_GENERATION_SUCCESS: () => t('Canvas generation finished'),
  },
  RiskReason: {
    blacklist: () => t('Ops Blacklist'),
    user_rate: () => t('User rate limit exceeded'),
    ip_rate: () => t('IP rate limit exceeded'),
    bind_rejected: () => t('Invitation binding rejected'),
    check_rejected: () => t('Voucher validation rejected'),
    redeem_rejected: () => t('Voucher redemption rejected'),
  },
  Failure: {
    'event processing failed': () => t('Event processing failed'),
    'ledger unavailable': () => t('Point ledger unavailable'),
  },
}

// 仅翻译对应操作自动写入的原因，人工备注即使与某个风控代码同名也原样展示。
export function auditReason(row: Row) {
  if (row.Action === 'billing_cancel' && row.Reason === 'user cancellation') {
    return t('Cancelled by user')
  }
  if (row.Action === 'bootstrap' && row.Reason === 'offline bootstrap') {
    return t('Initialize super administrator')
  }
  return String(row.Reason ?? '')
}

// 以字段语义格式化表格和审批值。定向福利始终核对用户名单。
export function fieldValue(
  key: string,
  value: unknown,
  kind?: unknown,
  names?: Usernames
): string {
  if (
    key === 'Audience' &&
    (value === 'users' || (kind === 'targeted' && value === 'all'))
  ) {
    return t('Selected users')
  }
  if (value == null || value === '') {
    return key === 'Source' ? t('Ops any') : '—'
  }
  if (key === 'Zone') return timeZoneLabel(String(value))
  if (key === 'ActorRole' && value === 0) return t('System')
  if (userFields.has(key)) {
    return operationUsername(value, names)
  }
  if (typeof value === 'string') {
    if (key === 'Object') return auditObject(value, names)
    if (
      Object.hasOwn(recordLabels, key) &&
      Object.hasOwn(recordLabels[key], value)
    ) {
      return recordLabels[key][value]()
    }
  }
  if (Array.isArray(value)) {
    if (key === 'Users' || key === 'Blacklist') {
      if (!value.length) return '—'
      if (!names) return t('{{count}} selected', { count: value.length })
      return value.map((id) => operationUsername(id, names)).join(', ')
    }
    const childKey = { Roles: 'Role', Categories: 'Category' }[key] ?? ''
    return value.map((v) => fieldValue(childKey, v)).join(', ') || '—'
  }
  if (typeof value === 'boolean') return value ? t('On') : t('Off')
  if (['Role', 'ActorRole'].includes(key)) {
    return t(`Ops role${value}`, { defaultValue: String(value) })
  }
  if (
    [
      'Start',
      'End',
      'ExpireAt',
      'ExpiresAt',
      'Deadline',
      'LastLoginAt',
    ].includes(key) &&
    typeof value === 'number'
  ) {
    if (!value) return key === 'ExpiresAt' ? t('Ops permanent') : '—'
    return new Date(value * 1000).toLocaleString()
  }
  if (
    ['CreateTime', 'UpdateTime'].includes(key) &&
    typeof value === 'string' &&
    !Number.isNaN(Date.parse(value))
  ) {
    return new Date(value).toLocaleString()
  }
  if (options[key] || ['Status', 'Action', 'Runtime', 'Result'].includes(key)) {
    return t(`Ops ${value}`, { defaultValue: String(value) })
  }
  if (
    typeof value === 'number' &&
    [
      'Amount',
      'FriendPoints',
      'Budget',
      'DailyBudget',
      'UserDaily',
      'UserTotal',
      'Balance',
      'Delta',
      'Remaining',
    ].includes(key)
  ) {
    return value.toLocaleString()
  }
  return typeof value === 'object' ? '—' : String(value)
}

// 切换参与范围时，旧名单即使内容未改，也需要展示本次实际生效的对象。
export function changeRows(previous: Row, next: Row, names?: Usernames) {
  const keys = new Set(changedKeys(previous, next))
  if (keys.has('Audience') || keys.has('Kind')) {
    if (next.Audience === 'users' || next.Kind === 'targeted') keys.add('Users')
    if (next.Audience === 'roles') keys.add('Roles')
  }
  return [...keys].map((key) => ({
    label: fieldLabel(key, next[key] ? next.Kind : previous.Kind),
    before: fieldValue(key, previous[key], previous.Kind, names),
    value: fieldValue(key, next[key], next.Kind, names),
  }))
}

const actions: Record<string, string> = {
  'account.reset': 'Reset password',
  'user.create': 'Add user',
  'user.edit': 'Edit user',
  'user.roles': 'Set roles',
  'user.bind': 'Bind email',
  'user.delete': 'Delete user',
  'user.status': 'Set status',
  'canvas.access': 'Manage roles, menus and dictionaries',
  'canvas.users': 'Manage users',
  'canvas.benefits': 'Gifts and support',
  'canvas.pricing': 'Model pricing',
  'canvas.pricing.add': 'Add model pricing',
  'canvas.pricing.edit': 'Edit model pricing',
  'canvas.reset': 'Reset prices',
  'canvas.products': 'Canvas membership and points',
  'canvas.products.add': 'Add',
  'canvas.products.edit': 'Edit',
  'canvas.products.remove': 'Delete',
  'canvas.products.list': 'Relist',
  'canvas.products.unlist': 'Take off sale',
  'canvas.purchase': 'Confirm order',
  'canvas.purchase.cancel': 'Cancel order',
  'canvas.orders': 'Confirm order',
  'canvas.quote': 'Order details',
  'canvas.cancel': 'Cancel order',
  'channel.save': 'Channel settings',
  'channel.sync': 'Fetch models',
  'channel.auto_sync': 'Fetch models',
  'channel.clear': 'Clear channel',
  'channel.sync.text': 'Language model',
  'channel.sync.video': 'Video Model',
  'channel.sync.image': 'Image model',
  billing_cancel: 'Cancel order',
  billing_refund: 'Billing refund',
  billing_query: 'Billing query',
  billing_settle: 'Billing settle',
  billing_price: 'Ops price',
  billing_policy: 'Ops policy',
  billing_service: 'Ops service',
  smtp: 'Outgoing mail (SMTP)',
  test: 'Send test email',
  epay: 'Epay gateway',
  issue: 'Generate vouchers',
  allow: 'Enable voucher',
  block: 'Disable voucher',
}

// 模块内的日志已显示业务名称，只显示具体操作。全站审计保留业务前缀。
export function auditAction(action: string, scoped = false) {
  if (action === 'account.local') return t('Convert to local account')
  if (action.startsWith('channel.sync.') && Object.hasOwn(actions, action)) {
    return `${t('Fetch models')} · ${t(actions[action])}`
  }
  if (action === 'bootstrap') return t('Initialize super administrator')
  if (action === 'channel.init') return t('Initialize channel')
  if (action === 'channel.upgrade') return t('Upgrade channel credentials')
  if (action === 'canvas.pricing.remove') {
    return `${t('Model pricing')} · ${t('Delete')}`
  }
  if (action.startsWith('canvas.products.') && Object.hasOwn(actions, action)) {
    if (scoped) return t(actions[action])
    return `${t('Canvas membership and points')} · ${t(actions[action])}`
  }
  if (Object.hasOwn(actions, action)) return t(actions[action])
  return fieldValue('Action', action)
}

// 识别审计中固定的业务对象和前缀，仅翻译类型，后缀保留可检索的业务编号。
const auditObjects: Record<string, string> = {
  global: 'System Settings',
  'admin/channel': 'Channel settings',
  'admin/channel/models': 'Model catalogs',
  'admin/channel/clear': 'Channel settings',
  'admin/smtp/test': 'Outgoing mail (SMTP)',
  SystemName: 'Site name',
  CreativeSMTPV1: 'Outgoing mail (SMTP)',
  CreativePointsEpayV1: 'Epay gateway',
  CreativeUpstreamChannelV1: 'Channel settings',
  'canvas/access': 'Access and dictionaries',
  'canvas/benefits': 'Gifts and support',
  'canvas/pricing': 'Model pricing',
  'canvas/pricing/reset': 'Reset prices',
  'canvas/products': 'Canvas membership and points',
  'canvas/free_unit_price': 'Free point value (CNY per point)',
  'canvas/model': 'Model',
  'canvas/pack': 'Point packs',
  'canvas/plan': 'Membership tiers',
  'canvas/users': 'User management',
  'billing/service': 'Ops service',
  'billing/price': 'Ops price',
  'billing/policy': 'Ops policy',
  'billing/epay': 'Epay gateway',
  activity: 'Ops ActivityID',
  order: 'Order number',
  event: 'Ops events',
  reward: 'Ops rewards',
  batch: 'Batch ID',
  voucher: 'Growth VoucherID',
}

// 将审计对象解析为业务名称，保留自定义标识及具体单号。
function auditObject(value: string, names?: Usernames) {
  if (/^user\/\d+$/.test(value)) return operationUsername(value.slice(5), names)
  if (Object.hasOwn(auditObjects, value)) return t(auditObjects[value])
  if (value.startsWith('admin/')) {
    return auditAction(value.split('/').at(-1) ?? value)
  }
  const nested = value.startsWith('canvas/') || value.startsWith('billing/')
  const prefix = value
    .split('/')
    .slice(0, nested ? 2 : 1)
    .join('/')
  if (!Object.hasOwn(auditObjects, prefix)) return value
  return `${t(auditObjects[prefix])} · ${value.slice(prefix.length + 1)}`
}
