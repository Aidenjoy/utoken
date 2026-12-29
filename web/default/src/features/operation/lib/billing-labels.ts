import { t } from 'i18next'

// 个人订单、后台订单与价目表使用相同的规格名称。音色 ID 和自定义规格保留原文。
export function billingSpec(capability: unknown, spec: unknown): string {
  if (capability === 'text' && spec === 'standard') {
    return t('Standard specification')
  }
  return String(spec ?? '')
}

// 订单和状态日志记录同一组服务端原因。核账凭证号、未知原因仍可按原文核对。
export function orderIssue(issue: string): string {
  switch (issue) {
    case 'expired before dispatch':
      return t('Order expired before dispatch')
    case 'submission interrupted':
      return t('Order submission interrupted')
    case 'reconciliation required':
      return t('Manual reconciliation required')
    case 'acceptance unknown':
      return t('Upstream acceptance unconfirmed')
    case 'upstream rejected or failed':
      return t('Upstream rejected the request or failed')
    case 'result exceeds storage limit':
      return t('Result exceeds the storage limit')
    case 'missing or out of range token usage':
      return t('Token usage missing or out of range')
    case 'cancelled before dispatch':
      return t('Order cancelled before dispatch')
    case 'dependency unavailable before dispatch':
      return t('Required task unavailable before dispatch')
  }
  if (issue.startsWith('reconciled ')) {
    return t('Reconciled with reference {{reference}}', {
      reference: issue.slice('reconciled '.length),
    })
  }
  return issue
}
