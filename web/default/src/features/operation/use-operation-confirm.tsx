import { useEffect, useRef, useState } from 'react'

import { OperationDialog, type ReviewOptions } from './OperationDialog'

// 异步确认只保留展示信息。离开页面或取消一律结束等待，不能继续旧操作。
export function useOperationConfirm() {
  const [review, setReview] = useState<ReviewOptions>()
  const pending = useRef<((result: FormData | null) => void) | null>(null)
  useEffect(
    () => () => {
      pending.current?.(null)
      pending.current = null
    },
    []
  )
  function confirm(options: ReviewOptions) {
    return new Promise<FormData | null>((resolve) => {
      if (pending.current) {
        resolve(null)
        return
      }
      pending.current = resolve
      setReview(options)
    })
  }
  function finish(data: FormData | null) {
    pending.current?.(data)
    pending.current = null
    setReview(undefined)
  }
  const dialog = review && (
    <OperationDialog
      {...review}
      onCancel={() => finish(null)}
      onConfirm={finish}
    />
  )
  return { confirm, dialog }
}
