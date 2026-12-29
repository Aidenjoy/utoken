import type { Order, PaymentForm } from './api'

// 仅在当前页面保留收银台窗口引用，不保存签名、付款表单或网关地址。
let cashier: { orderId: string; tab: Window } | undefined

// 只允许切回这笔订单仍然打开的支付页。窗口关闭或被网关隔离时不再提交表单。
export function cashierWindow(orderId: string): Window | undefined {
  if (cashier?.orderId === orderId && !cashier.tab.closed) return cashier.tab
}

// 校验本次建单返回的一次性表单，成功发起跳转后返回 true。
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

  // 在新页自身提交，先切断它对本站的访问。弹窗受限时沿用当前页支付。
  let tab: Window | null = null
  let form: HTMLFormElement | undefined
  try {
    tab = window.open('', '_blank')
    if (tab) tab.opener = null
    const doc = tab?.document ?? document
    form = doc.createElement('form')
    form.action = url.href
    form.method = 'POST'
    form.rel = 'noopener noreferrer'
    form.target = '_self'
    for (const [name, value] of Object.entries(payment.data)) {
      const field = doc.createElement('input')
      field.type = 'hidden'
      field.name = name
      field.value = value
      form.appendChild(field)
    }
    doc.body.appendChild(form)
    HTMLFormElement.prototype.submit.call(form)
    if (tab) cashier = { orderId: order.order_id, tab }
    return true
  } catch {
    tab?.close()
    return false
  } finally {
    form?.remove()
  }
}
