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

import { dictionaryTypeLabel, permissionLabel } from './canvas/labels'
import type { Row, Usernames } from './lib/api'
import { billingSpec } from './lib/billing-labels'
import {
  auditAction,
  auditReason,
  fieldLabel,
  fieldValue,
  userFields,
} from './lib/review'
import { useListUsernames } from './lib/use-list-usernames'
import { OperationRows, type OperationRow } from './OperationDialog'
import { UserLookupStatus } from './UserListField'

const labels: Record<string, string> = {
  KeyReplaced: 'Set new key',
  BaseURL: 'Base URL',
  ModelMapping: 'Model mapping',
  Catalogs: 'Model catalogs',
  Models: 'Available models',
  Remark: 'Remark',
  HasKey: 'Key configured',
  NeedsKey: 'Set new key',
  SyncedAt: 'Last synced',
  PreviousSource: 'Source',
  Address: 'Epay endpoint',
  Merchant: 'Epay merchant ID',
  PublicURL: 'Public site URL',
  CallbackURL: 'Callback base URL (optional)',
  Methods: 'Payment methods',
  Prices: 'Price tiers',
  Deleted: 'Deleted',
  InputTokens: 'Verified input tokens',
  OutputTokens: 'Verified output tokens',
  Settled: 'Billing Settled',
  Returned: 'Billing Returned',
  text: 'Language model',
  image: 'Image model',
  video: 'Video Model',
  id: 'Ops ID',
  roles: 'Role',
  role: 'Role',
  status: 'Status',
  deleted: 'Deleted',
  menus: 'Menus',
  permissions: 'Permissions',
  permission: 'Permission',
  dictionaries: 'Dictionaries',
  route: 'Route',
  type: 'Type',
  sort: 'Sort order',
  icon: 'Icon',
  enabled: 'Status',
  value: 'Data value',
  remark: 'Remark',
  created_at: 'Created at',
  last_login_at: 'Last login',
  action: 'Ops Action',
  amount: 'Point amount',
  delta: 'Ops Delta',
  balance: 'Ops Balance',
  create_time: 'Ops CreateTime',
  expires_at: 'Ops ExpiresAt',
  register_enabled: 'Registration gift',
  register_points: 'Registration points',
  register_days: 'Validity in days',
  login_enabled: 'Daily sign-in gift',
  login_points: 'Daily points',
  non_member_concurrency:
    'Concurrent tasks for non-members and expired members',
  non_member_storage_gb: 'Storage (GB)',
  support: 'Contact support',
  email: 'Email',
  qr_url: 'Support QR code',
  free_unit_price: 'Free point value (CNY per point)',
  model: 'Model ID',
  mode: 'Pricing mode',
  tags: 'Tags',
  billing_method: 'Billing method',
  image_input: 'Image input',
  audio_input: 'Audio input',
  audio_output: 'Audio output',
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
  kind: 'Type',
  cycle: 'Billing cycle',
  once: 'One-time purchase',
  year: 'Annual plan',
  quarter: 'Quarterly plan',
  month: 'Monthly plan',
  tag: 'Tier tagline',
  description: 'Product description',
  original_yuan: 'Original price (CNY)',
  renew_yuan: 'Renewal price (CNY)',
  rank: 'Rank',
  valid_years: 'Validity in years',
  valid_months: 'Validity in months',
  concurrency: 'Concurrency',
  storage_gb: 'Storage (GB)',
  models: 'Available models',
  price_cents: 'Price (CNY fen)',
  price_yuan: 'Current price (CNY)',
  paid_points: 'Paid points',
  bonus_points: 'Bonus points',
  period_points: 'Points per period',
  off_sale: 'Sale status',
  offer: 'Order details',
  total_points: 'Total points',
  days: 'Validity in days',
  unit_price: 'Unit price',
  monthly_amount: 'Monthly equivalent',
  reason: 'Ops Reason',
  upgrade: 'Upgrade membership',
  methods: 'Payment methods',
  test_quota: 'Test quota',
  auto_renew: 'Auto-renewal',
  upgrade_detail: 'Upgrade membership',
  period_end: 'Period expiry',
  batch_amount: 'Batch amount',
  allocation_amounts: 'Period amounts in order',
  period_difference: 'Difference per period',
}

// 币种、精度和单位沿用快照，不能把分为单位的历史数值展示成元。
function auditFieldLabel(key: string, kind: unknown, billing?: boolean) {
  // 计费配置与活动规则都有 Code、Mode 等字段，含义分别跟随原业务表单。
  if (billing) {
    if (key === 'Mode') return t('Pricing mode')
    if (key === 'Hint') return t('Growth Hint')
    return t(`Billing ${key}`, {
      defaultValue: Object.hasOwn(labels, key)
        ? t(labels[key])
        : fieldLabel(key, kind),
    })
  }
  if (Object.hasOwn(labels, key)) return t(labels[key])
  switch (key) {
    case 'Evidence':
      return t('Reconciliation reference')
    case 'CredentialVersion':
      return t('Credential version')
    case 'PasswordChanged':
    case 'password_changed':
      return t('Password changed')
    case 'Compliance':
      return t('Payment compliance')
    case 'requests':
      return t('Request count')
    case 'currency':
      return t('Currency')
    case 'exact_unit_price':
      return `${t('Unit price')} · ${t('Original values')}`
    case 'remaining_periods':
      return t('Remaining periods')
    case 'remaining_seconds':
      return t('Remaining seconds')
    case 'periods':
      return t('Number of periods')
    case 'clear_points':
      return t('Cleared points')
    case 'used_points':
      return t('Points used')
    case 'from_plan_id':
      return t('Original plan')
    case 'upgrade_unit_ratio':
      return t('Base price ratio')
    case 'payable_ratio':
      return t('Payment ratio')
    case 'purchasable':
      return t('Available for purchase')
  }
  if (key.endsWith('_cents')) {
    const cents = {
      original_cents: t('Original price'),
      renew_cents: t('Renewal price'),
      saving_cents: t('Discount'),
      monthly_cents: t('Monthly equivalent'),
      payable_cents: t('Amount due'),
      from_price_cents: t('Original plan'),
      allocation_cents: t('Period amounts in order'),
      subscription_cents: t('Membership'),
    }[key]
    if (cents) return `${cents} (${t('CNY fen')})`
  }
  return fieldLabel(key, kind)
}

const auditValues: Record<string, Record<string, string>> = {
  Source: { register: 'Registration gift', login: 'Daily sign-in gift' },
  methods: {
    test: 'Test quota',
    free: 'No payment required',
    alipay: 'Alipay',
    wxpay: 'WeChat Pay',
    qqpay: 'QQ Wallet',
  },
  roles: { member: 'Ops role1', operator: 'Ops role5', admin: 'Ops role10' },
  status: { '1': 'Enabled', '2': 'Disabled' },
  Status: { enabled: 'Enabled', disabled: 'Disabled', on: 'On', off: 'Off' },
  kind: { pack: 'Point packs', plan: 'Membership tiers' },
  cycle: {
    once: 'One-time purchase',
    year: 'Annual plan',
    quarter: 'Quarterly plan',
    month: 'Monthly plan',
  },
  mode: {
    token: 'Per token',
    second: 'Seconds by resolution',
    second_io: 'Input/output seconds by resolution',
    video_token: 'Tokens by resolution',
    image: 'Input/output images',
  },
  unit: {
    million_tokens: 'Per million tokens',
    second: 'Per second',
    image: 'Per image',
  },
  PreviousSource: {
    database: 'Database',
    environment: 'Environment variables',
    legacy: 'Legacy settings',
    none: 'None',
  },
}

type AuditView = {
  all?: boolean
  raw?: boolean
  order?: boolean
  billing?: boolean
  modelMapping?: boolean
}

// 原值视图也要经过字段脱敏与用户名解析，不能直接展示整份 JSON 快照。
function auditValue(
  key: string,
  value: unknown,
  view: AuditView,
  parent?: Row,
  names?: Usernames
): string {
  if (
    value == null ||
    value === '' ||
    userFields.has(key) ||
    key === 'Users' ||
    key === 'Blacklist'
  ) {
    return fieldValue(key, value, parent?.Kind, names)
  }
  if (view.raw) {
    return Array.isArray(value) ? value.join(', ') || '—' : String(value)
  }
  if (key === 'off_sale') return value ? t('Off sale') : t('On sale')
  if (view.order && key === 'Status') {
    return t(`Order ${value}`, { defaultValue: String(value) })
  }
  if (view.billing) {
    if (key === 'Spec') return billingSpec(parent?.Capability, value)
    if (
      [
        'Mode',
        'Business',
        'Capability',
        'CanvasMode',
        'Unit',
        'Status',
      ].includes(key)
    ) {
      return t(`Billing ${value}`, { defaultValue: String(value) })
    }
  }
  if (key === 'role') return fieldValue('Role', value)
  if (
    Array.isArray(value) &&
    ['permissions', 'roles', 'methods', 'Methods'].includes(key)
  ) {
    return (
      value.map((v) => auditValue(key.toLowerCase(), v, view)).join(' · ') ||
      '—'
    )
  }
  if (key === 'permission' || key === 'permissions') {
    return permissionLabel(String(value))
  }
  if (
    Object.hasOwn(auditValues, key) &&
    Object.hasOwn(auditValues[key], String(value))
  ) {
    return t(auditValues[key][String(value)])
  }
  if (key === 'type') {
    if (parent && 'permission' in parent && 'route' in parent) {
      if (value === 'menu') return t('Menu')
      if (value === 'button') return t('Button')
    }
    return dictionaryTypeLabel(String(value))
  }
  if (key === 'KeyReplaced' && value === true) return t('Replaced')
  if (['created_at', 'last_login_at', 'SyncedAt', 'period_end'].includes(key)) {
    return value ? new Date(Number(value) * 1000).toLocaleString() : '—'
  }
  return fieldValue(key, value, parent?.Kind, names)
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

// 同一条记录中并排核对前后值，整表定价优先呈现改动项。
function auditRows(
  before: unknown,
  after: unknown,
  name: string,
  names?: Usernames,
  path = '',
  view: AuditView = {},
  beforeParent?: Row,
  afterParent?: Row
): OperationRow[] {
  if (
    !view.all &&
    before === after &&
    (name !== 'Audience' || beforeParent?.Kind === afterParent?.Kind)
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
    // 顶层版本号只用于保存校验，嵌套的模型映射可能有同名别名。
    if (!beforeParent && !afterParent) {
      keys.delete('revision')
      keys.delete('Revision')
    }
    const list = Array.isArray(before) || Array.isArray(after)
    return [...keys].flatMap((key) => {
      let label =
        view.raw || name === 'ModelMapping'
          ? key
          : auditFieldLabel(key, right.Kind ?? left.Kind, view.billing)
      if (!view.raw && name !== 'ModelMapping' && key === 'items') label = ''
      // 积分调账记录的来源是赠礼类型，不能套用活动的事件来源。
      if (
        !view.raw &&
        key === 'Source' &&
        (right.action === 'grant' || right.action === 'debit')
      ) {
        label = t('Source')
      }
      // 用户管理快照已有 username，避免在详情重复显示内部账号编号。
      if (
        name !== 'ModelMapping' &&
        key === 'id' &&
        ('username' in right || 'username' in left)
      ) {
        return []
      }
      if (list) {
        const item = (right[key] ?? left[key]) as Row | undefined
        label = [
          `#${Number(key) + 1}`,
          item?.model,
          item?.spec,
          item?.name,
          item?.cycle && auditValue('cycle', item.cycle, view),
        ]
          .filter(Boolean)
          .join(' · ')
      }
      // 商品在售时后端省略 off_sale，只有整个商品不存在时才应显示空值。
      const sale = !view.raw && key === 'off_sale'
      const oldValue = Object.hasOwn(left, key) ? left[key] : undefined
      const newValue = Object.hasOwn(right, key) ? right[key] : undefined
      return auditRows(
        sale && left.kind ? !!oldValue : oldValue,
        sale && right.kind ? !!newValue : newValue,
        key,
        names,
        [path, label].filter(Boolean).join(' / '),
        name === 'ModelMapping' ? { ...view, modelMapping: true } : view,
        left,
        right
      )
    })
  }
  // 模型别名可能恰好与时间、权限等字段同名，脱敏后只展示原始映射。
  const field = view.modelMapping
    ? ''
    : ({ expires_at: 'ExpiresAt', create_time: 'CreateTime', action: 'Action' }[
        name
      ] ?? name)
  const value = auditValue(field, after, view, afterParent, names)
  if (before === undefined) return [{ label: path, value }]
  const previous = auditValue(field, before, view, beforeParent, names)
  // 同人数的名单仍可能换人，不能用加载中或无权限时的计数来判断差异。
  if (
    !view.all &&
    Array.isArray(after) &&
    Array.isArray(before) &&
    before.length === after.length &&
    before.every((item, i) => item === after[i])
  ) {
    return []
  }
  return [{ label: path, before: previous, value }]
}

export function BenefitChanges(props: {
  row: Row
  all: boolean
  raw: boolean
}) {
  const { t } = useTranslation()
  const before = snapshot(props.row.Previous)
  const after = snapshot(props.row.Current)
  if (!before && !after) {
    return (
      <span className='text-muted-foreground'>{t('Records unavailable')}</span>
    )
  }
  const changes = auditRows(before, after, '', undefined, '', {
    all: props.all,
    raw: props.raw,
  })
  return changes.length ? (
    <div className='text-start whitespace-normal @2xl/list:min-w-64'>
      <OperationRows rows={changes} />
    </div>
  ) : (
    <span className='text-muted-foreground'>{t('Content not modified!')}</span>
  )
}

type RecordDetailProps = {
  row: Row
  audit: boolean
  names?: Usernames
  moduleTitle?: string
}

// 打开详情时批量读取快照涉及的用户，操作人和时间标签沿用所在列表的口径。
function RecordBody(props: RecordDetailProps) {
  const { t } = useTranslation()
  const [all, setAll] = useState(false)
  const [raw, setRaw] = useState(false)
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
    if (action === 'smtp') before = undefined
    else if (action.startsWith('billing_')) before = { Status: before }
    else before = { balance: before }
  }
  const info = [
    'ActorID',
    'ActorRole',
    'Object',
    'CreateTime',
    'Result',
    'RequestID',
  ].map((key) => ({
    label:
      props.moduleTitle && key === 'CreateTime'
        ? t('Operation time')
        : fieldLabel(key),
    value:
      raw && key === 'Object' && !String(row[key]).startsWith('user/')
        ? String(row[key])
        : fieldValue(key, row[key], undefined, props.names),
  }))
  if (raw) info.unshift({ label: t('Operation code'), value: action })
  if (row.Reason) {
    info.push({
      label:
        row.Result === 'failed' && after == null
          ? t('Ops Failure')
          : t('Ops Reason'),
      value: raw ? String(row.Reason) : auditReason(row),
    })
  }
  let label = fieldLabel(name)
  if (action === 'site') label = t('Site name')
  if (action === 'issue') label = t('Generate vouchers')
  if (action === 'canvas.pricing' && row.Object === 'canvas/free_unit_price') {
    label = t('Free point value (CNY per point)')
  }
  const structured = after !== null && typeof after === 'object'
  // 定价未改动时，服务端只记录保存前后的两个版本号。
  const revisionOnly =
    action === 'canvas.pricing' &&
    row.Object === 'canvas/pricing' &&
    !structured
  const adjustment = ['grant', 'debit', 'refund'].includes(action)
  const changes = revisionOnly
    ? []
    : auditRows(before, after, name, names, structured ? '' : label, {
        all,
        raw,
        billing: [
          'billing_price',
          'billing_policy',
          'billing_service',
        ].includes(action),
        order:
          action.startsWith('billing_') &&
          String(row.Object).startsWith('order/'),
      })
  return (
    <div className='space-y-4'>
      <OperationRows rows={info} />
      {lookupStatus}
      <div className='flex flex-wrap gap-x-5 gap-y-1 text-sm'>
        {structured && !adjustment && (
          <label className='flex min-h-9 items-center gap-2'>
            <input
              type='checkbox'
              checked={all}
              onChange={(e) => setAll(e.target.checked)}
            />
            {t('View all')}
          </label>
        )}
        <label className='flex min-h-9 items-center gap-2'>
          <input
            type='checkbox'
            checked={raw}
            onChange={(e) => setRaw(e.target.checked)}
          />
          {t('Original values')}
        </label>
      </div>
      {revisionOnly && row.Result === 'success' && (
        <p>{t('Content not modified!')}</p>
      )}
      {!!changes.length && <OperationRows rows={changes} />}
    </div>
  )
}

// 运营审计与活动版本共用可滚动详情框，列表只挂载触发按钮。
export function RecordDetails(props: RecordDetailProps) {
  const { t } = useTranslation()
  const action = auditAction(String(props.row.Action), !!props.moduleTitle)
  const title =
    props.moduleTitle && props.moduleTitle !== action
      ? `${props.moduleTitle} · ${action}`
      : action
  return (
    <Dialog>
      <DialogTrigger render={<Button size='sm' variant='outline' />}>
        {t('Details')}
        <span className='sr-only'>
          {props.audit
            ? ` ${title} · ${fieldValue('Object', props.row.Object, undefined, props.names)}`
            : ` ${t('Ops Revision')} ${props.row.Revision}`}
        </span>
      </DialogTrigger>
      <DialogContent className='min-w-0 sm:max-w-xl'>
        <DialogHeader>
          <DialogTitle className='pe-6 wrap-anywhere'>
            {props.audit ? title : t('Ops Rule')}
          </DialogTitle>
        </DialogHeader>
        <div className='max-h-[65dvh] min-w-0 overflow-auto overscroll-contain pe-1 wrap-anywhere'>
          <RecordBody {...props} />
        </div>
      </DialogContent>
    </Dialog>
  )
}
