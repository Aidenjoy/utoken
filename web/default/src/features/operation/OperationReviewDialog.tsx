import { useTranslation } from 'react-i18next'

import { canvasTime, formatPoints } from '@/features/rewards/canvas-api'

import type { Row } from './lib/api'
import {
  changeRows,
  fieldLabel,
  fieldValue,
  type OperationReview,
} from './lib/review'
import { useListUsernames } from './lib/use-list-usernames'
import {
  OperationDialog,
  type OperationRow,
  type ReviewOptions,
} from './OperationDialog'
import { UserLookupStatus } from './UserListField'

// 确认前按动作展示生效对象及规则，展示用的原值和提案不随表单提交。
export function OperationReviewDialog({
  review,
  busy,
  error,
  onCancel,
  onSubmit,
}: {
  review: OperationReview
  busy: boolean
  error?: string
  onCancel: () => void
  onSubmit: (body: Row) => void
}) {
  const { t } = useTranslation()
  const { action, body, previous, code, proposal } = review
  const lookup = useListUsernames(
    previous?.Users,
    action === 'risk' && previous?.Blacklist,
    (body.Rule as Row | undefined)?.Users,
    action === 'risk' && (body.Settings as Row | undefined)?.Blacklist,
    proposal?.Users
  )
  const { names } = lookup
  const points = /^\/api\/operation\/points\/(\d+)\/(grant|debit)$/.exec(action)
  const verb = points?.[2] ?? (action === 'event' ? 'retry' : action)
  const labels: Record<string, string> = {
    grant: t('Grant points'),
    debit: t('Deduct points'),
    settings: t('Save system settings'),
    risk: t('Save risk controls'),
    create: t('Save draft'),
    edit: t('Save changes'),
    copy: t('Copy campaign'),
  }
  const label = labels[verb] ?? t(`Ops ${verb}`)
  const rows: OperationRow[] = []
  const fields: ReviewOptions['fields'] = []
  const add = (key: string, value: unknown, kind?: unknown) =>
    rows.push({
      label: fieldLabel(key, kind),
      value: fieldValue(key, value, kind, names),
    })

  if (points) {
    add('Username', previous?.Username)
    rows.push(
      { label: t('Point source'), value: t('Test quota') },
      { label: t('Point category'), value: t('Free points') },
      {
        label: t('Source'),
        value:
          body.source === 'register'
            ? t('Registration gift')
            : t('Daily sign-in gift'),
      },
      {
        label: t('Point amount'),
        value: `${verb === 'grant' ? '+' : '−'}${formatPoints(String(body.amount))}`,
      }
    )
    if (verb === 'grant') {
      rows.push({
        label: t('Expires at (UTC+8)'),
        value: canvasTime(Number(body.expires_at)),
      })
    }
  } else if (action === 'site') {
    rows.push({
      label: t('Site name'),
      before: String(body.Previous),
      value: String(body.Name),
    })
  } else if (body.Settings) {
    rows.push(...changeRows(previous ?? {}, body.Settings as Row, names))
  } else if (action === 'role') {
    add('Username', previous?.Username)
    rows.push(...changeRows({ Role: previous?.Role }, { Role: body.Role }))
  } else if (['event', 'retry', 'approve', 'cancel'].includes(action)) {
    rows.push({
      label: t(action === 'event' ? 'Ops events' : 'Ops rewards'),
      value: `#${body.ID}`,
    })
    for (const key of ['Username', 'ActivityID', 'Amount', 'Status']) {
      if (previous?.[key] != null) add(key, previous[key])
    }
  } else {
    const rule = (body.Rule ?? previous ?? {}) as Row
    add('Code', code ?? body.Code)
    const next =
      proposal && ['accept', 'decline'].includes(action) ? proposal : rule
    if (action !== 'copy' && (previous || next !== rule)) {
      const current = previous ?? rule
      if (current.Name === next.Name) add('Name', current.Name)
      rows.push(...changeRows(current, next, names))
    } else {
      const keys = ['Name', 'Kind', 'Audience']
      if (rule.Kind === 'targeted' || rule.Audience === 'users') {
        keys.push('Users')
      }
      if (rule.Audience === 'roles') keys.push('Roles')
      keys.push('Amount')
      if (rule.Kind === 'invitation') keys.push('FriendPoints')
      if (rule.Kind === 'streak') keys.push('Target')
      if (rule.Tiers) keys.push('Tiers')
      for (const key of keys) add(key, rule[key], rule.Kind)
      if (action === 'copy') {
        add('Status', 'draft')
        fields.push({
          name: 'Code',
          label: t('New campaign code'),
          pattern: '^[a-zA-Z0-9_-]{1,60}$',
          patternMessage: t(
            'Use 1–60 letters, digits, underscores or hyphens.'
          ),
        })
      } else {
        add('Budget', rule.Budget)
        add('Mode', rule.Mode)
        add('Expiry', rule.Expiry)
        if (rule.Expiry === 'days') add('Days', rule.Days)
        if (rule.Expiry === 'date') add('ExpireAt', rule.ExpireAt)
        if (rule.Start) add('Start', rule.Start)
        if (rule.End) add('End', rule.End)
        if (rule.Zone) add('Zone', rule.Zone)
        // 启停由动作决定，随请求发送的 Rule 仍是当前快照。
        if (action === 'enable' || action === 'disable') {
          rows.push(
            ...changeRows(
              { Enabled: rule.Enabled },
              { Enabled: action === 'enable' }
            )
          )
        } else {
          add('Enabled', rule.Enabled)
        }
        add('Visible', rule.Visible)
      }
    }
  }

  return (
    <OperationDialog
      title={t('Confirm {{action}}', { action: label })}
      description={
        points ? t('Point adjustments take effect immediately.') : undefined
      }
      confirmLabel={label}
      destructive={[
        'debit',
        'cancel',
        'disable',
        'end',
        'archive',
        'decline',
        'reject',
      ].includes(verb)}
      busy={busy}
      disabled={lookup.loading || lookup.failed}
      error={error}
      rows={rows}
      fields={fields}
      onCancel={onCancel}
      onConfirm={(data) =>
        onSubmit({
          ...body,
          ...(action === 'copy' ? { Code: data.get('Code') } : {}),
        })
      }
    >
      <UserLookupStatus lookup={lookup} />
    </OperationDialog>
  )
}
