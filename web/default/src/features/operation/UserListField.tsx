import { X } from 'lucide-react'
import { useContext, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { readBusiness } from '@/lib/operation-client'

import { operationUsername } from './lib/review'
import {
  DirectoryOperator,
  lookupUsernames,
  type UserLookup,
} from './lib/use-list-usernames'
import { OperationDialog } from './OperationDialog'
import { type AccountOption, UserPicker } from './UserPicker'

// 定向活动、黑名单和计费试用名单共用用户名选择器，提交仍使用本地编号。
export function UserListField(props: {
  label: string
  ids: number[]
  lookup: UserLookup
  onChange: (ids: number[]) => void
}) {
  const { t } = useTranslation()
  const id = useId()
  const uid = useContext(DirectoryOperator)
  const [search, setSearch] = useState('')
  const [bulk, setBulk] = useState(false)
  const ids = [...new Set(props.ids)]
  return (
    <div className='grid min-w-0 gap-1.5 text-sm'>
      <div className='flex flex-wrap items-center justify-between gap-1'>
        <label htmlFor={uid ? id : undefined} className='font-medium'>
          {props.label}
        </label>
        <div className='flex gap-2'>
          {ids.length > 0 && (
            <Button
              type='button'
              size='sm'
              variant='ghost'
              onClick={() => props.onChange([])}
            >
              {t('Clear')}
            </Button>
          )}
          <Button
            type='button'
            size='sm'
            variant='outline'
            onClick={() => setBulk(true)}
          >
            {t('Add multiple users')}
          </Button>
        </div>
      </div>
      {uid ? (
        <UserPicker
          id={id}
          uid={uid}
          resource='users'
          search={search}
          onSearch={setSearch}
          onSelect={(item) => {
            if (!ids.includes(item.id)) props.onChange([...ids, item.id])
            setSearch('')
          }}
        />
      ) : null}
      <UserLookupStatus lookup={props.lookup} showPermission={!uid} />
      {ids.length > 0 && (
        <div
          className='flex max-h-32 flex-wrap gap-1 overflow-auto'
          aria-live='polite'
        >
          {props.lookup.names
            ? ids.map((user) => {
                const name = operationUsername(user, props.lookup.names)
                return (
                  <button
                    type='button'
                    key={user}
                    className='bg-muted hover:bg-accent inline-flex min-h-7 max-w-full min-w-0 items-center gap-1 rounded-md px-2 text-xs max-sm:min-h-10'
                    aria-label={`${t('Remove')} ${name}`}
                    onClick={() =>
                      props.onChange(ids.filter((id) => id !== user))
                    }
                  >
                    <span className='wrap-anywhere'>{name}</span>
                    <X aria-hidden className='size-3 shrink-0' />
                  </button>
                )
              })
            : t('{{count}} selected', { count: ids.length })}
        </div>
      )}
      {bulk && (
        <BulkUsers
          key={uid}
          canSearch={!!uid}
          close={() => setBulk(false)}
          add={(added) => {
            props.onChange([...new Set([...ids, ...added])])
            setBulk(false)
          }}
        />
      )}
    </div>
  )
}

// 批量添加必须全部匹配才更新名单。兼容已有编号清单的导入，但不回填或展示已有账号编号。
function BulkUsers(props: {
  canSearch: boolean
  close: () => void
  add: (ids: number[]) => void
}) {
  const { t } = useTranslation()
  const [byId, setById] = useState(!props.canSearch)
  const [drafts, setDrafts] = useState({ names: '', ids: '' })
  const mode = byId ? 'ids' : 'names'
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  // 单次查询限制路径长度，按输入顺序还原账号。纯数字用户名也走用户名查询。
  async function add(data: FormData) {
    const entries = [
      ...new Set(
        String(data.get('users') ?? '')
          .split(/[,，\s]+/)
          .filter(Boolean)
      ),
    ]
    if (!entries.length) return setError(t('This field is required.'))
    setBusy(true)
    try {
      if (byId) {
        if (
          entries.some(
            (v) =>
              !/^\d+$/.test(v) ||
              !Number.isSafeInteger(Number(v)) ||
              Number(v) <= 0
          )
        ) {
          return setError(t('Enter positive whole numbers only.'))
        }
        const ids = entries.map(Number)
        if (props.canSearch) {
          const names = await lookupUsernames(ids)
          if (ids.some((id) => !names[id])) {
            return setError(
              t('Some users could not be found. Check the list and try again.')
            )
          }
        }
        props.add(ids)
        return
      }
      const ids = new Map<string, number>()
      for (let i = 0; i < entries.length; i += 20) {
        const params = new URLSearchParams()
        for (const entry of entries.slice(i, i + 20)) {
          params.append('names', entry.toLowerCase())
        }
        const options = await readBusiness<AccountOption[]>(
          `/api/operation/admin/users?${params}`,
          {
            skipBusinessError: true,
            skipErrorHandler: true,
          }
        )
        for (const user of options) ids.set(user.username, user.id)
      }
      const missing: string[] = []
      const matched: number[] = []
      for (const entry of entries) {
        const id = ids.get(entry.toLowerCase())
        if (id) matched.push(id)
        else missing.push(entry)
      }
      if (missing.length) {
        setError(
          t('Usernames not found: {{names}}', { names: missing.join(', ') })
        )
        return
      }
      props.add(matched)
    } catch {
      setError(t('Records unavailable'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <OperationDialog
      title={t('Add multiple users')}
      confirmLabel={t('Add')}
      busy={busy}
      error={error}
      onCancel={props.close}
      onConfirm={(data) => void add(data)}
    >
      <label className='grid gap-2 text-sm'>
        {byId
          ? t('Comma separated IDs')
          : t('Separate usernames with commas or line breaks.')}
        <Textarea
          name='users'
          value={drafts[mode]}
          disabled={busy}
          onChange={(e) => {
            setDrafts({ ...drafts, [mode]: e.target.value })
            setError('')
          }}
        />
      </label>
      {props.canSearch && (
        <label className='mt-3 flex items-center gap-2 text-sm'>
          <input
            type='checkbox'
            checked={byId}
            disabled={busy}
            onChange={(e) => {
              setById(e.target.checked)
              setError('')
            }}
          />
          {t('Import by user ID')}
        </label>
      )}
    </OperationDialog>
  )
}

// 编辑、历史记录和保存确认共用目录状态，避免把请求失败误读成空名单。
export function UserLookupStatus(props: {
  lookup: UserLookup
  showPermission?: boolean
}) {
  const { t } = useTranslation()
  if (props.lookup.loading) {
    return (
      <p className='text-sm' role='status'>
        {t('Loading...')}
      </p>
    )
  }
  if (props.lookup.restricted || props.showPermission) {
    return (
      <p className='text-muted-foreground text-xs'>
        {t('You need user directory access to see usernames.')}
      </p>
    )
  }
  if (!props.lookup.failed) return null
  return (
    <p role='alert' className='text-destructive text-sm'>
      {t('Records unavailable')}{' '}
      <button
        className='underline'
        type='button'
        onClick={() => void props.lookup.retry()}
      >
        {t('Retry')}
      </button>
    </p>
  )
}
