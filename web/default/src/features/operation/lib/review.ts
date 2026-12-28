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

// 定向福利始终核对用户名单，即使未叠加新老用户或角色筛选。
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
  if (
    key === 'Object' &&
    typeof value === 'string' &&
    /^user\/\d+$/.test(value)
  ) {
    return operationUsername(value.slice(5), names)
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
  'canvas.benefits': 'Gifts and support',
  'canvas.pricing': 'Model pricing',
  'canvas.products': 'Canvas membership and points',
  'channel.save': 'Channel settings',
  'channel.sync': 'Fetch models',
  'channel.clear': 'Clear channel',
  billing_refund: 'Billing refund',
  billing_query: 'Billing query',
  billing_settle: 'Billing settle',
  billing_price: 'Ops price',
  billing_policy: 'Ops policy',
  billing_service: 'Ops service',
  epay: 'Epay gateway',
  issue: 'Generate vouchers',
  allow: 'Enable voucher',
  block: 'Disable voucher',
}

// 服务端动作码保持可检索，表格与详情共用后台已有的业务名称。
export function auditAction(action: string) {
  if (action.startsWith('channel.sync.')) {
    return `${t('Fetch models')} · ${action.slice('channel.sync.'.length)}`
  }
  if (Object.hasOwn(actions, action)) return t(actions[action])
  return fieldValue('Action', action)
}
