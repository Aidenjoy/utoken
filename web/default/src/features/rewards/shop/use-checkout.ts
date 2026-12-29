import { useMutation, useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { operationRequestId } from '@/lib/operation-client'
import { useAuthStore } from '@/stores/auth-store'

import { type Order, type PaymentForm, type Selection, shopPost } from './api'
import { openCashier } from './payment'
import {
  clearPending,
  existingOrder,
  type Pending,
  readPending,
  readReviews,
  type Review,
  storageKey,
} from './pending'

// 下单前保存购买意图，确认单号后只允许查单或返回原收银台。
export function useCheckout(operator: number, target?: number) {
  const uid = target === undefined ? operator : `${operator}:for:${target}`
  const { t } = useTranslation()
  const client = useQueryClient()
  const [selection, setSelection] = useState<Selection>()
  const [pending, setPending] = useState(() => readPending(uid))
  const [reviews, setReviews] = useState(() => readReviews(uid))
  const [order, setOrder] = useState<Pending | Review | undefined>(pending)
  const [error, setError] = useState('')
  const submitting = useRef(false)
  const active = useRef(true)

  useEffect(() => {
    active.current = true
    return () => {
      active.current = false
    }
  }, [])

  // 查阅核对单不替换当前待付款的意图。
  function showOrder(reference: Pending | Review) {
    setSelection(undefined)
    setOrder(reference)
  }

  // 只为尚无单号的原意图建单。等待锁或网络时，其他标签页可能已完成这一步。
  async function createOrder(intent: Pending) {
    const stored = readPending(uid)
    if (
      !active.current ||
      useAuthStore.getState().auth.user?.id !== operator ||
      stored?.key !== intent.key
    ) {
      return
    }
    if (stored.orderId) return showOrder(stored)
    const { payment_form, ...order } = await shopPost<
      Order & { payment_form?: PaymentForm }
    >('orders', intent.checkout, intent.key, undefined, target)

    // 离开页面时保留未确认的原请求，返回后可以用同一幂等键取回订单。
    const current = readPending(uid)
    if (
      !active.current ||
      useAuthStore.getState().auth.user?.id !== operator ||
      current?.key !== intent.key
    ) {
      return
    }
    if (current.orderId) return showOrder(current)
    const saved = { ...intent, orderId: order.order_id }
    localStorage.setItem(storageKey(uid), JSON.stringify(saved))
    showOrder(saved)
    if (
      order.status === 'pending' &&
      intent.checkout.payable_cents > 0 &&
      !order.qr_code &&
      !openCashier(order, payment_form)
    ) {
      setError(t('Cashier unavailable. Check this order before trying again.'))
    }
  }

  const create = useMutation({
    retry: false,
    gcTime: 0,
    // 同一账号跨标签恢复时串行建单，避免两个响应分别向网关提交同一表单。
    mutationFn: (intent: Pending) =>
      navigator.locks
        ? navigator.locks.request(storageKey(uid), () => createOrder(intent))
        : createOrder(intent),
    onError: (failure, intent) => {
      const stored = readPending(uid)
      if (stored?.key === intent.key && stored.orderId) return showOrder(stored)
      const status = isAxiosError(failure)
        ? failure.response?.status
        : undefined
      // 明确拒绝的新请求未建单。超时或未知结果只能带原键重试。
      if (
        !intent.orderId &&
        status &&
        [400, 401, 403, 404, 409, 422, 429].includes(status)
      ) {
        clearPending(uid, intent.key)
        setPending(undefined)
        setOrder(undefined)
        setSelection(undefined)
        setError(
          t(
            'The order was rejected. Check your membership and current offers before trying again.'
          )
        )
        void client.invalidateQueries({ queryKey: ['canvas', operator] })
        return
      }
      showOrder(intent)
      if (
        intent.checkout.method === 'test' &&
        intent.checkout.payable_cents === 0
      ) {
        setError(
          t(
            'Order not confirmed. Retry only this request to avoid duplicate orders.'
          )
        )
        return
      }
      setError(
        t(
          'The payment request could not be confirmed. Check the order or retry with the same request.'
        )
      )
    },
    onSettled: () => {
      submitting.current = false
    },
  })

  // 确认报价前再次检查其他窗口写入的订单，核对单永远不能重放付款。
  function submit(intent: Pending) {
    if (submitting.current) return
    setError('')
    const stored = existingOrder(uid, intent.checkout)
    if (
      stored &&
      (!('key' in stored) || stored.key !== intent.key || stored.orderId)
    ) {
      showOrder(stored)
      return
    }
    if (!stored) {
      try {
        localStorage.setItem(storageKey(uid), JSON.stringify(intent))
      } catch {
        setError(t('Enable browser storage to safely resume this order.'))
        return
      }
    }
    submitting.current = true
    create.mutate(intent)
  }

  return {
    pending,
    reviews,
    order,
    selection,
    error,
    busy: create.isPending,
    select: (item: Selection) => {
      setError('')
      const stored = existingOrder(uid, item)
      if (stored) return showOrder(stored)
      setSelection(item)
    },
    confirm: (checkout: Pending['checkout']) =>
      submit({ checkout, key: operationRequestId() }),
    closeQuote: () => {
      setError('')
      setSelection(undefined)
      void client.invalidateQueries({
        queryKey: ['canvas', operator, 'shop', target],
      })
    },
    reopen: showOrder,
    retry: () => {
      if (order && 'key' in order && !order.orderId) submit(order)
    },
    closeOrder: () => {
      setOrder(undefined)
      setError('')
      setPending(readPending(uid))
      setReviews(readReviews(uid))
    },
  }
}
