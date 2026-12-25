import { useMutation } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { api } from '@/lib/api'
// 验证码和重置邮件只在发送成功后启动倒计时，同时依赖后端跨窗口限频。
export function useMail(purpose: 'register' | 'reset') {
  const { t } = useTranslation()
  const [remaining, set] = useState(0)
  useEffect(() => {
    if (!remaining) return
    const timer = window.setTimeout(() => set((v) => v - 1), 1000)
    return () => clearTimeout(timer)
  }, [remaining])
  const request = useMutation({
    mutationFn: async (email: string) => {
      const { data } = await api.post('/api/user/verification', {
        email: email.trim(),
        purpose,
      })
      if (!data.success) throw new Error(data.message)
    },
    retry: false,
    gcTime: 0,
    onSuccess: () => {
      set(60)
      toast.success(
        purpose === 'reset'
          ? t('Reset email sent. Check your inbox.')
          : t('Verification code sent.')
      )
    },
  })
  return {
    remaining,
    busy: request.isPending || remaining > 0,
    send: request.mutate,
  }
}
