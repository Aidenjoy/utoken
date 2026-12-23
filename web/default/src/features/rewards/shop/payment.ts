import type { Order, PaymentForm } from './api'

// 沿用易支付原收银台。只提交本次建单响应，不从地址栏、订单查询或本地缓存恢复签名。
export function openCashier(order: Order, payment?: PaymentForm): boolean {
  if (
    order.status !== 'pending' ||
    order.expires_at <= order.server_time ||
    payment?.message !== 'success' ||
    !payment.data?.sign ||
    payment.data.type !== order.method ||
    payment.data.out_trade_no !== `CV${order.order_id}`
  ) {
    return false
  }

  let url: URL
  try {
    url = new URL(payment.url)
  } catch {
    return false
  }
  if (
    url.protocol !== 'https:' ||
    url.username ||
    url.password ||
    !url.pathname.endsWith('/submit.php') ||
    url.search ||
    url.hash
  ) {
    return false
  }

  const form = document.createElement('form')
  form.action = url.href
  form.method = 'POST'
  form.rel = 'noopener noreferrer'
  if (
    !/Safari/.test(navigator.userAgent) ||
    /Chrome/.test(navigator.userAgent)
  ) {
    form.target = '_blank'
  }
  for (const [name, value] of Object.entries(payment.data)) {
    const field = document.createElement('input')
    field.type = 'hidden'
    field.name = name
    field.value = value
    form.appendChild(field)
  }
  document.body.appendChild(form)
  try {
    HTMLFormElement.prototype.submit.call(form)
    return true
  } finally {
    form.remove()
  }
}
