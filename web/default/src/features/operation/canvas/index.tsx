import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { AlertCircle, RotateCcw } from 'lucide-react'
import { type ReactNode, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { api } from '@/lib/api'
import { type BusinessResponse, readBusiness } from '@/lib/operation-client'

import { OperationDialog } from '../OperationDialog'
import { AccessEditor } from './AccessEditor'
import { Benefits } from './Benefits'
import { Directory } from './Directory'
import { Accounts, Usage } from './Ledger'
import { Members, Customers } from './Members'
import { canOpen, type Permissions } from './permissions'
import { Pricing } from './Pricing'
import { Products } from './Products'
import {
  type EditorProps,
  schemas,
  type Settings,
  type SettingsReview,
  type Tab,
} from './schema'

type Props = {
  uid: number
  role: number
  permissions: Permissions
  tab: Tab
  initialUsername?: string
  onAdjust?: (user: { id: number; username: string }) => void
  onDenied: () => void
}

// 用户积分管理沿用工作台授权的调账入口，商品和会员仍共享同一份配置版本。
export function CanvasSettings(props: Props) {
  const { uid, permissions, tab, role } = props
  const writable = canOpen(permissions, tab, true)
  if (tab === 'usage') return <Usage uid={uid} />
  if (tab === 'accounts') {
    return (
      <Accounts
        uid={uid}
        initialUsername={props.initialUsername}
        onAdjust={props.onAdjust}
        canReadUsage={canOpen(permissions, 'usage')}
        sourceOrder={
          permissions.dictionaries?.flatMap((d) =>
            [...(d.items ?? [])]
              .sort((a, b) => a.sort - b.sort)
              .map((item) => item.id)
          ) ?? []
        }
      />
    )
  }
  if (tab === 'members') {
    return (
      <Members
        uid={uid}
        role={role}
        writable={writable}
        canManageUsers={canOpen(permissions, 'directory', true)}
      />
    )
  }
  if (tab === 'customers') return <Customers uid={uid} writable={writable} />
  if (tab === 'directory') {
    return (
      <Directory
        uid={uid}
        writable={writable}
        role={role}
        roles={permissions.roles ?? []}
      />
    )
  }
  if (tab === 'access') return <AccessEditor uid={uid} writable={writable} />
  if (props.tab === 'benefits') {
    return (
      <Section
        {...props}
        scope='benefits'
        editor={(fields) => <Benefits {...fields} />}
      />
    )
  }
  if (props.tab === 'pricing') {
    return (
      <Section
        {...props}
        scope='pricing'
        editor={(fields) => <Pricing {...fields} permissions={permissions} />}
      />
    )
  }
  return (
    <Section
      {...props}
      scope='products'
      editor={(fields) => (
        <Products {...fields} kind={props.tab === 'packs' ? 'pack' : 'plan'} />
      )}
    />
  )
}

// 只接受完整配置。接口返回缺项时停止编辑，防止下次全量覆盖。
function checked<K extends keyof Settings>(
  scope: K,
  data: unknown
): Settings[K] {
  const result = schemas[scope].safeParse(data)
  if (!result.success) throw new Error('Incomplete canvas settings')
  return result.data as Settings[K]
}

// 三组配置分别读写。保存带原 revision，发生并发冲突后仅允许重新核对。
function Section<K extends keyof Settings>(
  props: Props & {
    scope: K
    editor: (fields: EditorProps<K>) => ReactNode
  }
) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const endpoint = `/api/operation/canvas/${props.scope}`
  const key = ['operation', props.uid, endpoint]
  const [review, setReview] = useState<SettingsReview & { next: Settings[K] }>()
  const query = useQuery({
    queryKey: key,
    queryFn: async ({ signal }) =>
      checked(
        props.scope,
        await readBusiness<unknown>(endpoint, {
          signal,
          timeout: 10000,
          skipErrorHandler: true,
        })
      ),
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })
  const save = useMutation({
    mutationFn: async (draft: Settings[K]) => {
      const reset = props.scope === 'pricing' && review?.reset
      const { data } = await api.request<BusinessResponse<unknown>>({
        url: reset ? `${endpoint}/reset` : endpoint,
        method: reset ? 'post' : 'put',
        data: reset
          ? { revision: draft.revision }
          : checked(props.scope, draft),
        headers: { 'X-Operation': '1' },
        timeout: 15000,
        skipErrorHandler: true,
        skipBusinessError: true,
      })
      if (!data.success) throw new Error(data.message)
      return checked(props.scope, data.data)
    },
    // 失败信息固定显示在确认按钮上方，避免全局错误提示重复遮挡表单。
    onError: () => undefined,
    onSuccess: async (saved) => {
      await client.cancelQueries({ queryKey: key })
      client.setQueryData(key, saved)
      setReview(undefined)
      toast.success(t('Saved'))
      void client.invalidateQueries({ queryKey: ['canvas', props.uid] })
      void client.invalidateQueries({ queryKey: key })
    },
    retry: false,
  })
  const forbidden = [query.error, save.error].some(
    (error) => isAxiosError(error) && error.response?.status === 403
  )
  const { onDenied } = props
  useEffect(() => {
    if (forbidden) onDenied()
  }, [forbidden, onDenied])
  if (forbidden) return null
  if (!query.data || query.error) {
    if (query.isFetching) {
      return (
        <div role='status' className='bg-card space-y-5 rounded-xl border p-5'>
          <span className='sr-only'>{t('Loading...')}</span>
          {[0, 1, 2, 3].map((row) => (
            <div
              key={row}
              className='bg-muted h-10 rounded-lg first-of-type:w-1/3 motion-safe:animate-pulse'
            />
          ))}
        </div>
      )
    }
    return (
      <div
        role='alert'
        className='bg-card flex flex-wrap items-center gap-3 rounded-xl border p-5 text-sm'
      >
        <AlertCircle aria-hidden className='text-destructive size-5' />
        <span className='flex-[1_1_14rem]'>
          {t('Unable to load the complete settings. Editing is disabled.')}
        </span>
        <Button variant='outline' onClick={() => void query.refetch()}>
          <RotateCcw aria-hidden />
          {t('Retry')}
        </Button>
      </div>
    )
  }
  const conflict =
    isAxiosError(save.error) && save.error.response?.status === 409
  let action = review?.remove ? t('Take off sale') : t('Publish changes')
  if (review?.reset) action = t('Reset prices')
  if (review?.deleteModel) action = t('Delete')
  const publishTitle = review?.remove
    ? t('Take this tier off sale?')
    : t('Publish these changes?')
  let error: string | undefined
  if (save.error) {
    error = conflict
      ? t(
          'Another administrator updated these settings. Reload and review the new version before editing again.'
        )
      : t(
          'Could not confirm the save. Check your connection and the latest settings.'
        )
  }
  return (
    <section className='bg-card @container min-w-0 rounded-xl border'>
      <div key={props.scope === 'pricing' ? 'pricing' : query.data.revision}>
        {props.editor({
          data: query.data,
          uid: props.uid,
          writable: canOpen(props.permissions, props.tab, true),
          confirm: (next, summary) => {
            if (!canOpen(props.permissions, props.tab, true)) return
            save.reset()
            setReview({ next, ...summary })
          },
        })}
      </div>
      {review && (
        <OperationDialog
          title={review.deleteModel || review.reset ? action : publishTitle}
          description={review.description}
          rows={review.rows}
          confirmLabel={conflict ? t('Reload latest settings') : action}
          destructive={
            (review.remove || review.deleteModel || review.reset) && !conflict
          }
          busy={save.isPending}
          error={error}
          onCancel={() => setReview(undefined)}
          onConfirm={() => {
            if (conflict) {
              setReview(undefined)
              void query.refetch()
              return
            }
            save.mutate(review.next)
          }}
        />
      )}
    </section>
  )
}
