import { t } from 'i18next'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'

import type { Row, Usernames } from './lib/api'
import { auditAction, fieldLabel, fieldValue, userFields } from './lib/review'
import { useListUsernames } from './lib/use-list-usernames'
import { OperationRows, type OperationRow } from './OperationDialog'
import { UserLookupStatus } from './UserListField'

const labels: Record<string, string> = {
  KeyReplaced: 'Set new key',
  id: 'Ops ID',
  action: 'Ops Action',
  amount: 'Point amount',
  delta: 'Ops Delta',
  balance: 'Ops Balance',
  create_time: 'Ops CreateTime',
  expires_at: 'Ops ExpiresAt',
  revision: 'Ops Revision',
  register_enabled: 'Registration gift',
  register_points: 'Registration points',
  register_days: 'Validity in days',
  login_enabled: 'Daily sign-in gift',
  login_points: 'Daily points',
  non_member_concurrency:
    'Concurrent tasks for non-members and expired members',
  email: 'Support email',
  qr_url: 'Support QR code',
  free_unit_price: 'Free point value (CNY per point)',
  model: 'Model ID',
  spec: 'Specification',
  unit: 'Pricing unit',
  multiplier: 'Price multiplier',
  input: 'Input',
  output: 'Output',
  cache_read: 'Cache read',
  cache_write: 'Cache write',
  video_with_input: 'With video input',
  video_without_input: 'Without video input',
  name: 'Name',
  price_cents: 'Price (CNY fen)',
  price_yuan: 'Current price (CNY)',
  paid_points: 'Paid points',
  bonus_points: 'Bonus points',
  period_points: 'Points per period',
  off_sale: 'Off sale',
}

// 兼容调账前的纯数字余额、配置 JSON 和早期字符串。大整数不经 JS Number 转换。
function snapshot(raw: unknown): unknown {
  if (typeof raw !== 'string' || /^-?\d+$/.test(raw.trim())) return raw
  try {
    return JSON.parse(raw)
  } catch {
    return /^\s*[[{]/.test(raw) ? t('Records unavailable') : raw
  }
}

// 只跟随已知的规则和配置容器，避免把金额、历史版本、角色或业务单号当作用户。
function snapshotUsers(value: unknown): number[] {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return []
  const ids: number[] = []
  for (const [key, field] of Object.entries(value)) {
    if (userFields.has(key) && /^\d+$/.test(String(field))) {
      ids.push(Number(field))
    } else if (
      (key === 'Users' || key === 'Blacklist') &&
      Array.isArray(field)
    ) {
      for (const id of field) ids.push(Number(id))
    } else if (
      ['Rule', 'Proposal', 'Data', 'Policy', 'Settings'].includes(key)
    ) {
      ids.push(...snapshotUsers(field))
    }
  }
  return ids
}

// 同一条记录中并排核对前后值，整表定价优先呈现改动项。只在打开时展开快照。
function auditRows(
  before: unknown,
  after: unknown,
  name: string,
  names?: Usernames,
  path = '',
  all = false,
  beforeKind?: unknown,
  afterKind?: unknown
): OperationRow[] {
  if (
    !all &&
    before === after &&
    (name !== 'Audience' || beforeKind === afterKind)
  ) {
    return []
  }
  if (
    /password|secret|credential|cipher|private.?key|api.?key|^key$|^token$|access.?token/i.test(
      name
    )
  ) {
    return [{ label: path, value: t('Redacted') }]
  }
  // 角色和分类列表沿用复核页的翻译。只有商品、模型等对象列表需要按项展开。
  const structured = [before, after].some((value) => {
    if (Array.isArray(value)) {
      return value.some((item) => item && typeof item === 'object')
    }
    return value !== null && typeof value === 'object'
  })
  if (structured) {
    const left = before && typeof before === 'object' ? (before as Row) : {}
    const right = after && typeof after === 'object' ? (after as Row) : {}
    const keys = new Set([...Object.keys(left), ...Object.keys(right)])
    const list = Array.isArray(before) || Array.isArray(after)
    return [...keys].flatMap((key) => {
      let label = Object.hasOwn(labels, key)
        ? t(labels[key])
        : fieldLabel(key, right.Kind ?? left.Kind)
      if (key === 'items') label = ''
      // 用户管理快照已有 username，避免在详情重复显示内部账号编号。
      if (key === 'id' && ('username' in right || 'username' in left)) return []
      if (list) {
        const item = (right[key] ?? left[key]) as Row | undefined
        label = [
          `#${Number(key) + 1}`,
          item?.model,
          item?.spec,
          item?.name,
          item?.cycle,
        ]
          .filter(Boolean)
          .join(' · ')
      }
      return auditRows(
        Object.hasOwn(left, key) ? left[key] : undefined,
        Object.hasOwn(right, key) ? right[key] : undefined,
        key,
        names,
        [path, label].filter(Boolean).join(' / '),
        all,
        left.Kind,
        right.Kind
      )
    })
  }
  const field =
    { expires_at: 'ExpiresAt', create_time: 'CreateTime', action: 'Action' }[
      name
    ] ?? name
  const value =
    name === 'KeyReplaced' && after === true
      ? t('Replaced')
      : fieldValue(field, after, afterKind, names)
  if (before === undefined) return [{ label: path, value }]
  const previous = fieldValue(field, before, beforeKind, names)
  // 同人数的名单仍可能换人，不能用加载中或无权限时的计数来判断差异。
  if (
    !all &&
    Array.isArray(after) &&
    Array.isArray(before) &&
    before.length === after.length &&
    before.every((item, i) => item === after[i])
  ) {
    return []
  }
  return [{ label: path, before: previous, value }]
}

// 仅打开详情时批量读取快照涉及的用户。列表的操作人和对象沿用该页已有映射。
function RecordBody(props: { row: Row; audit: boolean; names?: Usernames }) {
  const { t } = useTranslation()
  const [all, setAll] = useState(false)
  const row = props.row
  let before = props.audit ? snapshot(row.Previous) : undefined
  const after = snapshot(props.audit ? row.Current : row.Rule)
  const lookup = useListUsernames(snapshotUsers(before), snapshotUsers(after))
  const { names } = lookup
  const lookupStatus = <UserLookupStatus lookup={lookup} />
  if (!props.audit) {
    const rows = auditRows(
      undefined,
      after,
      'Rule',
      names,
      typeof after === 'object' ? '' : t('Ops Rule')
    )
    return rows.length ? (
      <>
        {lookupStatus}
        <OperationRows rows={rows} />
      </>
    ) : (
      <p>{t('Records unavailable')}</p>
    )
  }
  const action = String(row.Action)
  let name = 'Status'
  if (action === 'role' || action === 'bootstrap') name = 'Role'
  if (action === 'site') name = 'Name'
  if (action === 'issue') name = 'Count'
  if (
    before != null &&
    after &&
    typeof after === 'object' &&
    typeof before !== 'object'
  ) {
    before = action.startsWith('billing_')
      ? { Status: before }
      : { balance: before }
  }
  const info = [
    'ActorID',
    'ActorRole',
    'Object',
    'CreateTime',
    'Result',
    'RequestID',
  ].map((key) => ({
    label: fieldLabel(key),
    value: fieldValue(key, row[key], undefined, props.names),
  }))
  if (row.Reason) {
    info.push({
      label:
        row.Result === 'failed' && after == null
          ? t('Ops Failure')
          : t('Ops Reason'),
      value: String(row.Reason),
    })
  }
  let label = fieldLabel(name)
  if (action === 'site') label = t('Site name')
  if (action === 'issue') label = t('Generate vouchers')
  const structured = after !== null && typeof after === 'object'
  const adjustment = ['grant', 'debit', 'refund'].includes(action)
  const changes = auditRows(
    before,
    after,
    name,
    names,
    structured ? '' : label,
    all
  )
  return (
    <div className='space-y-4'>
      <OperationRows rows={info} />
      {lookupStatus}
      {structured && !adjustment && (
        <label className='flex items-center gap-2 text-sm'>
          <input
            type='checkbox'
            checked={all}
            onChange={(e) => setAll(e.target.checked)}
          />
          {t('View all')}
        </label>
      )}
      {!!changes.length && <OperationRows rows={changes} />}
    </div>
  )
}

// 运营审计与活动版本共用可滚动详情框，列表只挂载触发按钮。
export function RecordDetails(props: {
  row: Row
  audit: boolean
  names?: Usernames
}) {
  const { t } = useTranslation()
  return (
    <Dialog>
      <DialogTrigger render={<Button size='sm' variant='outline' />}>
        {t('Details')}
        <span className='sr-only'>
          {props.audit
            ? ` ${auditAction(String(props.row.Action))} · ${fieldValue('Object', props.row.Object, undefined, props.names)}`
            : ` ${t('Ops Revision')} ${props.row.Revision}`}
        </span>
      </DialogTrigger>
      <DialogContent className='min-w-0 sm:max-w-xl'>
        <DialogHeader>
          <DialogTitle className='pe-6 wrap-anywhere'>
            {props.audit
              ? auditAction(String(props.row.Action))
              : t('Ops Rule')}
          </DialogTitle>
        </DialogHeader>
        <div className='max-h-[65dvh] min-w-0 overflow-auto overscroll-contain pe-1 wrap-anywhere'>
          <RecordBody {...props} />
        </div>
      </DialogContent>
    </Dialog>
  )
}
