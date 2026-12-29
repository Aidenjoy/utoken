import { useMutation, useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { canvasTime } from '@/features/rewards/canvas-api'
import { api } from '@/lib/api'
import { getRoleLabel } from '@/lib/roles'

import { selectClass } from '../lib/schema'
import { OperationDialog } from '../OperationDialog'
import { Field } from './Fields'
import type { Role } from './permissions'
import { base, RecordTable } from './RecordTable'

type User = {
  id: number
  username: string
  email: string
  role: number
  roles: string[]
  status: number
  deleted: boolean
  requests: number
  created_at: number
  last_login_at: number
}
type Action = 'create' | 'edit' | 'bind' | 'roles' | 'status' | 'delete'
type Change = { action: Action; users: User[]; status?: number }
type Request = {
  action: Action
  ids: number[]
  username?: string
  email?: string
  password?: string
  status?: number
  role?: number
  roles?: string[]
}

// 用户管理提交账号变更，删除资格由服务端按最新账户状态判定。
function useManageAccount(uid: number, onSaved: () => void) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const write = useMutation({
    mutationFn: async (payload: Request) => {
      const { data } = await api.post(`${base}users`, payload, {
        headers: { 'X-Operation': '1' },
        skipBusinessError: true,
        skipErrorHandler: true,
      })
      if (!data.success) throw new Error(data.message)
    },
    retry: false,
    gcTime: 0,
    onError: () => undefined,
    onSuccess: async () => {
      onSaved()
      toast.success(t('Saved'))
      await client.invalidateQueries({ queryKey: ['operation', uid] })
    },
  })
  const error = isAxiosError(write.error)
    ? write.error.response?.data?.message
    : write.error?.message
  const requestError = typeof error === 'string' ? error : t('Request failed')
  return { write, error: write.isError ? requestError : undefined }
}

// 删除前展示目标账号，成功后关闭确认框并清空列表选择。
function DeleteAccount(props: {
  uid: number
  id: number
  username: string
  close: () => void
  onSaved: () => void
}) {
  const { t } = useTranslation()
  const { write, error } = useManageAccount(props.uid, () => {
    props.close()
    props.onSaved()
  })
  return (
    <OperationDialog
      title={t('Delete user')}
      confirmLabel={t('Confirm')}
      busy={write.isPending}
      destructive
      description={t(
        'Users with points or membership history cannot be deleted.'
      )}
      rows={[{ label: t('Username'), value: props.username }]}
      error={error}
      onCancel={props.close}
      onConfirm={() => write.mutate({ action: 'delete', ids: [props.id] })}
    />
  )
}

// 普通账号与运营按服务器角色层级展示，管理动作只针对当前选择；不提供直接修改余额的表单。
export function Directory(props: {
  uid: number
  writable: boolean
  role: number
  roles: Role[]
}) {
  const { t } = useTranslation()
  const [selected, set] = useState<User[]>([])
  const [change, edit] = useState<Change>()
  const [request, review] = useState<Request>()
  const statuses: Record<string, string> = {
    1: t('Enabled'),
    2: t('Disabled'),
    3: t('Automatically disabled'),
    4: t('Deleted'),
  }
  const labels = {
    create: t('Add user'),
    edit: t('Edit user'),
    bind: t('Bind email'),
    roles: t('Set roles'),
    status: t('Set status'),
    delete: t('Delete user'),
  }
  const operator = props.role === 5
  const { write, error } = useManageAccount(props.uid, () => {
    review(undefined)
    edit(undefined)
    set([])
  })
  function start(action: Action, users: User[], status?: number) {
    write.reset()
    edit({ action, users, status })
    if (action === 'status') {
      review({ action, ids: users.map((u) => u.id), status })
    }
  }
  const userNames = change?.users.map((u) => u.username).join(' · ')
  function roleLabels(role: number, ids: string[] = []) {
    const names = ids
      .filter(
        (id) =>
          !(
            (role === 1 && id === 'member') ||
            (role === 5 && id === 'operator') ||
            (role === 10 && id === 'admin')
          )
      )
      .map((id) => props.roles.find((r) => r.id === id)?.name ?? id)
    return [getRoleLabel(role), ...names].join(' · ')
  }
  let description: string | undefined
  if (request?.role && request.role > 1 && !request.roles?.length) {
    description =
      request.action === 'create'
        ? t('The default permissions for this account level will apply.')
        : t('Clearing all roles revokes canvas management access.')
  }
  const direct = change?.action === 'status' || change?.action === 'delete'
  return (
    <>
      <RecordTable<User>
        uid={props.uid}
        path='users'
        filters={[
          { key: 'username', title: t('Username') },
          { key: 'email', title: t('Email') },
          { key: 'status', title: t('Status'), choices: statuses },
        ]}
        onPage={() => set([])}
        actions={(rows) =>
          props.writable && (
            <div className='flex flex-wrap items-center gap-2 border-b p-3 text-sm max-sm:[&_button]:min-h-11'>
              <label className='me-auto flex min-h-9 items-center gap-2'>
                <input
                  type='checkbox'
                  checked={
                    selected.length > 0 &&
                    rows.every(
                      (u) =>
                        u.deleted ||
                        u.role >= props.role ||
                        selected.some((s) => s.id === u.id)
                    )
                  }
                  onChange={(e) =>
                    set(
                      e.target.checked
                        ? rows.filter((u) => !u.deleted && u.role < props.role)
                        : []
                    )
                  }
                />
                {t('{{count}} selected', { count: selected.length })}
              </label>
              {[1, 2].map((status) => (
                <Button
                  key={status}
                  variant='outline'
                  disabled={!selected.length}
                  onClick={() => start('status', selected, status)}
                >
                  {status === 1 ? t('Enable') : t('Disable')}
                </Button>
              ))}
              {!operator && (
                <Button
                  variant='outline'
                  disabled={!selected.length}
                  onClick={() => start('roles', selected)}
                >
                  {labels.roles}
                </Button>
              )}
              <Button onClick={() => start('create', [])}>
                {labels.create}
              </Button>
            </div>
          )
        }
        columns={[
          [
            t('Username'),
            (u) => (
              <label className='flex items-center gap-2'>
                {props.writable && !u.deleted && u.role < props.role && (
                  <input
                    type='checkbox'
                    aria-label={u.username}
                    checked={selected.some((v) => v.id === u.id)}
                    onChange={(e) =>
                      set(
                        e.target.checked
                          ? [...selected, u]
                          : selected.filter((v) => v.id !== u.id)
                      )
                    }
                  />
                )}
                <span className='min-w-0 wrap-anywhere'>{u.username}</span>
              </label>
            ),
          ],
          [
            t('Status'),
            (u) => (
              <span title={t('{{count}} requests', { count: u.requests })}>
                {u.deleted ? t('Deleted') : statuses[u.status]}
              </span>
            ),
          ],
          [t('Role'), (u) => roleLabels(u.role, u.roles)],
          [t('Email'), (u) => u.email],
          [t('Created at'), (u) => canvasTime(u.created_at)],
          [
            t('Last login'),
            (u) => (u.last_login_at ? canvasTime(u.last_login_at) : ''),
          ],
          [
            t('Actions'),
            (u) =>
              props.writable &&
              !u.deleted &&
              u.role < props.role && (
                <div className='flex flex-wrap gap-1 sm:min-w-40 max-sm:[&_button]:min-h-11'>
                  {!operator && (
                    <Button
                      size='sm'
                      variant='outline'
                      onClick={() => start('edit', [u])}
                    >
                      {t('Edit')}
                    </Button>
                  )}
                  <Button
                    size='sm'
                    variant='outline'
                    onClick={() => start('status', [u], u.status === 1 ? 2 : 1)}
                  >
                    {u.status === 1 ? t('Disable') : t('Enable')}
                  </Button>
                  {!operator && (
                    <Button
                      size='sm'
                      variant='ghost'
                      onClick={() =>
                        u.email
                          ? toast.info(t('An email address is already bound.'))
                          : start('bind', [u])
                      }
                    >
                      {labels.bind}
                    </Button>
                  )}
                  <Button
                    size='sm'
                    variant='ghost'
                    className='text-destructive'
                    onClick={() => start('delete', [u])}
                  >
                    {t('Delete')}
                  </Button>
                </div>
              ),
          ],
        ]}
      />
      {change && !direct && (
        <Sheet
          open
          onOpenChange={(open) => {
            if (!open) edit(undefined)
          }}
        >
          <SheetContent
            aria-describedby={undefined}
            className='w-full overflow-y-auto sm:max-w-md'
          >
            <SheetHeader>
              <SheetTitle>{labels[change.action]}</SheetTitle>
            </SheetHeader>
            <AccountForm
              change={change}
              roles={props.roles}
              role={props.role}
              review={review}
            />
          </SheetContent>
        </Sheet>
      )}
      {change?.action === 'delete' && (
        <DeleteAccount
          uid={props.uid}
          id={change.users[0].id}
          username={change.users[0].username}
          close={() => edit(undefined)}
          onSaved={() => set([])}
        />
      )}
      {request && change && (
        <OperationDialog
          title={labels[request.action]}
          confirmLabel={t('Confirm')}
          busy={write.isPending}
          description={description}
          rows={[
            {
              label: t('Username'),
              before: userNames || undefined,
              value: request.username ?? userNames,
            },
            ...(request.email
              ? [{ label: t('Email'), value: request.email }]
              : []),
            ...(request.status
              ? [{ label: t('Status'), value: statuses[request.status] }]
              : []),
            ...(request.role
              ? [
                  {
                    label: t('Role'),
                    value: roleLabels(request.role, request.roles),
                  },
                ]
              : []),
          ]}
          error={error}
          onCancel={() => {
            write.reset()
            review(undefined)
            if (direct) edit(undefined)
          }}
          onConfirm={() => write.mutate(request)}
        />
      )}
    </>
  )
}

// 用户变更先核对再提交。混合等级必须显式选择目标身份，批量角色仅预选所有账号共有的项。
function AccountForm(props: {
  change: Change
  roles: Role[]
  role: number
  review: (request: Request) => void
}) {
  const { t } = useTranslation()
  const { change, review } = props
  const userNames = change.users.map((u) => u.username).join(' · ')
  const operator = props.role === 5
  const first = change.users[0]
  // 仅超级管理员创建新账号或管理已有管理员时可选 10。批量操作不得把普通用户升为管理员。
  const maySetAdmin =
    props.role === 100 && change.users.every((user) => user.role === 10)
  const roleChoices = maySetAdmin ? [1, 5, 10] : [1, 5]
  const mixedRoles = change.users.some((user) => user.role !== first?.role)

  return (
    <form
      className='space-y-4 px-4 pb-6'
      onSubmit={(e) => {
        e.preventDefault()
        const form = new FormData(e.currentTarget)
        const payload: Request = {
          action: change.action,
          ids: change.users.map((u) => u.id),
        }
        if (change.action === 'bind') {
          payload.email = String(form.get('email')).trim()
        } else {
          if (change.action !== 'roles') {
            payload.username = String(form.get('username')).trim()
            payload.password = String(form.get('password') ?? '')
          }
          payload.role = operator ? 1 : Number(form.get('role'))
          payload.roles = form.getAll('roles').map(String)
        }
        review(payload)
      }}
    >
      {userNames && <p className='wrap-anywhere'>{userNames}</p>}
      {(change.action === 'create' || change.action === 'edit') && (
        <>
          <Field
            name='username'
            label={t('Username')}
            required
            minLength={3}
            maxLength={32}
            defaultValue={first?.username}
            autoComplete='off'
          />
          <Field
            name='password'
            type='password'
            label={t('Password')}
            placeholder={
              first
                ? t('Leave blank to keep the current password.')
                : t('8–20 characters')
            }
            required={!first}
            minLength={8}
            maxLength={20}
            autoComplete='new-password'
          />
        </>
      )}
      {change.action === 'bind' ? (
        <Field name='email' label={t('Email')} type='email' required />
      ) : (
        !operator && (
          <>
            <label className='grid gap-2'>
              {t('Role')}
              <select
                name='role'
                className={selectClass}
                defaultValue={mixedRoles ? '' : (first?.role ?? 1)}
                required
              >
                {mixedRoles && (
                  <option disabled value=''>
                    {t('Choose a role')}
                  </option>
                )}
                {roleChoices.map((role) => (
                  <option key={role} value={role}>
                    {getRoleLabel(role)}
                  </option>
                ))}
              </select>
            </label>
            <p className='text-sm font-medium'>
              {t('Custom roles (optional)')}
            </p>
            <p className='text-muted-foreground text-sm'>
              {change.action === 'create'
                ? t(
                    'The default permissions for this account level will apply if no roles are selected.'
                  )
                : t('Clearing all roles revokes canvas management access.')}
            </p>
            {props.roles.map((role) => (
              <label className='flex items-center gap-2' key={role.id}>
                <input
                  type='checkbox'
                  name='roles'
                  value={role.id}
                  defaultChecked={
                    !!first &&
                    change.users.every((user) => user.roles?.includes(role.id))
                  }
                />
                {role.name}
              </label>
            ))}
          </>
        )
      )}
      <Button type='submit'>{t('Review changes')}</Button>
    </form>
  )
}
