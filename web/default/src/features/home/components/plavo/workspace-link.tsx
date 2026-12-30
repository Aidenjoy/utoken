import { Link } from '@tanstack/react-router'
import { ArrowRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { CREATIVE_HOME } from '@/lib/app-mode'
import { useAuthStore } from '@/stores/auth-store'

/** 官网各入口共用同一工作台落点，访客完成登录后仍能看到所选案例。 */
export function WorkspaceLink(props: { className: string; showcase?: string }) {
  const { t } = useTranslation()
  const signedIn = useAuthStore((s) => Boolean(s.auth.user))
  let label = signedIn
    ? t('Open workspace')
    : t('Sign in to open the workspace')
  let redirect = CREATIVE_HOME
  if (props.showcase) {
    redirect += `?showcase=${encodeURIComponent(props.showcase)}`
    label = signedIn
      ? t('View example in workspace')
      : t('Sign in to view this example in the workspace')
  }

  return (
    <Link
      to={signedIn ? CREATIVE_HOME : '/sign-in'}
      search={signedIn ? { showcase: props.showcase } : { redirect }}
      className={props.className}
    >
      {label}
      <ArrowRight className='size-4 shrink-0' aria-hidden />
    </Link>
  )
}
