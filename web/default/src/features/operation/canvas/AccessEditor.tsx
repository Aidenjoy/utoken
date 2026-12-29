import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { canvasTime } from '@/features/rewards/canvas-api'
import { api } from '@/lib/api'
import { operationRequestId, readBusiness } from '@/lib/operation-client'

import { selectClass } from '../lib/schema'
import { OperationDialog } from '../OperationDialog'
import { Field } from './Fields'
import {
  canOpen,
  scopes,
  type Permissions,
  type Role,
  type Menu,
  type Dictionary,
  type DictionaryItem,
  type Access,
} from './permissions'
import {
  base,
  Pager,
  RecordDialog,
  Rows,
  size,
  type Column,
} from './RecordTable'

type Item = Role | Menu | Dictionary | DictionaryItem
type Group = 'roles' | 'menus' | 'dictionaries' | 'items'
type Review = { next: Access; remove: boolean; name: string }
const permissions = [...new Set(Object.values(scopes))].flatMap((k) =>
  ['accounts', 'usage'].includes(k) ? [k] : [k, `${k}.write`]
)
// 来源类型与流水写入约定固定，不能通过删除父字典或改类型绕开子项保护。
const sourceTypes = new Set([
  'Arrival Source',
  'Consume Source',
  'Expire Source',
])

// 角色和菜单共用权限名称，表单回填与提交始终使用服务端原始标识。
function usePermissionLabel() {
  const { t } = useTranslation()
  const labels: Record<string, string> = {
    benefits: t('View gift and support settings'),
    'benefits.write': t('Edit gift and support settings'),
    products: t('View point packs and membership plans'),
    'products.write': t('Edit point packs and membership plans'),
    pricing: t('View model pricing'),
    'pricing.write': t('Edit model pricing'),
    usage: t('View usage logs'),
    accounts: t('View user point balances'),
    members: t('View members'),
    'members.write': t('Buy or upgrade memberships for users'),
    shop: t('View store customers'),
    'shop.write': t('Buy point packs for users'),
    users: t('View users'),
    'users.write': t('Manage users'),
    access: t('View roles, menus and dictionaries'),
    'access.write': t('Manage roles, menus and dictionaries'),
  }
  return (permission: string) => labels[permission] ?? permission
}

// 角色、菜单、字典使用同一服务端版本。提交失败保留修改，不重复应用旧版本。
export function AccessEditor(props: { uid: number; writable: boolean }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [group, select] = useState<Group>('roles')
  const [dict, open] = useState<string>()
  const [review, confirm] = useState<Review>()
  const [editing, edit] = useState<{ row?: Item; permissions?: boolean }>()
  const endpoint = `${base}access`
  const { data, isError, refetch } = useQuery({
    queryKey: ['operation', props.uid, endpoint],
    queryFn: ({ signal }) => readBusiness<Access>(endpoint, { signal }),
    retry: false,
    refetchOnWindowFocus: false,
    gcTime: 0,
  })
  const save = useMutation({
    mutationFn: async (draft: Access) => {
      const res = await api.put(endpoint, draft, {
        headers: { 'X-Operation': '1' },
        skipErrorHandler: true,
        skipBusinessError: true,
      })
      if (!res.data.success) throw new Error(res.data.message)
    },
    retry: false,
    onError: () => undefined,
    onSuccess: async () => {
      edit(undefined)
      confirm(undefined)
      toast.success(t('Saved'))
      // 先同步本人最新权限，避免在失去模块权限后再次请求旧配置。
      const key = ['operation', props.uid, 'canvas-access']
      await client.invalidateQueries({ queryKey: key, exact: true })
      const current = client.getQueryState<Permissions>(key)
      if (current?.status !== 'success' || !canOpen(current.data, 'access')) {
        return
      }
      await client.invalidateQueries({
        queryKey: ['operation', props.uid, endpoint],
      })
    },
  })
  if (isError) {
    return (
      <Button variant='outline' onClick={() => void refetch()}>
        {t('Retry')}
      </Button>
    )
  }
  if (!data) return <p role='status'>{t('Loading...')}</p>
  const titles = {
    roles: t('Roles'),
    menus: t('Menus'),
    dictionaries: t('Dictionaries'),
    items: t('Dictionary items'),
  }
  const parent = data.dictionaries?.find((d) => d.id === dict)
  const current = parent ? 'items' : group
  const rows = parent
    ? parent.items
    : data[group as keyof Pick<Access, 'roles' | 'menus' | 'dictionaries'>]
  const locked = !!parent && sourceTypes.has(parent.type)
  const error = isAxiosError(save.error)
    ? save.error.response?.data?.message
    : save.error?.message
  const requestError = typeof error === 'string' ? error : t('Request failed')
  const table = (section: Group, values: Item[], immutable: boolean) => (
    <AccessTable
      key={section}
      group={section}
      items={values}
      writable={props.writable}
      fixed={immutable}
      open={open}
      edit={edit}
      remove={(item) => prepare(section, values, item, true)}
    />
  )
  function prepare(section: Group, values: Item[], item: Item, remove = false) {
    if (!data) return
    const exists = values.some((i) => i.id === item.id)
    const items = exists
      ? values
          .filter((v) => !remove || v.id !== item.id)
          .map((v) => (v.id === item.id ? item : v))
      : [item, ...values]
    const next =
      section === 'items'
        ? {
            ...data,
            dictionaries: data.dictionaries.map((d) =>
              d.id === parent?.id
                ? { ...d, items: items as DictionaryItem[] }
                : d
            ),
          }
        : { ...data, [section]: items }
    confirm({ next, remove, name: 'value' in item ? item.value : item.name })
  }
  // 子项编辑和二次确认置于对应父弹窗内，Escape 只关闭最上层，保留列表与草稿。
  const approval = review && (
    <OperationDialog
      title={
        review.remove ? t('Confirm deletion') : t('Publish these changes?')
      }
      confirmLabel={review.remove ? t('Delete') : t('Confirm')}
      rows={[{ label: titles[current], value: review.name }]}
      destructive={review.remove}
      busy={save.isPending}
      error={save.isError ? requestError : undefined}
      onCancel={() => {
        save.reset()
        confirm(undefined)
      }}
      onConfirm={() => save.mutate(review.next)}
    />
  )
  let editor = approval
  if (editing) {
    editor =
      current === 'roles' && editing.row && !editing.permissions ? (
        <Sheet
          open
          onOpenChange={(open) => {
            if (!open && !review) edit(undefined)
          }}
        >
          <SheetContent
            aria-describedby={undefined}
            className='w-full overflow-y-auto sm:max-w-md'
          >
            <SheetHeader>
              <SheetTitle>
                {titles.roles} · {t('Edit')}
              </SheetTitle>
            </SheetHeader>
            <div className='px-4 pb-4'>
              <AccessForm
                group='roles'
                row={editing.row}
                locked={false}
                onSubmit={(item) => prepare('roles', data.roles, item)}
              />
            </div>
            {approval}
          </SheetContent>
        </Sheet>
      ) : (
        <RecordDialog
          title={`${titles[current]} · ${editing.row ? t('Edit') : t('Add')}`}
          close={() => {
            if (!review) edit(undefined)
          }}
        >
          <AccessForm
            group={current}
            row={editing.row}
            permissions={editing.permissions}
            locked={locked}
            onSubmit={(item) => prepare(current, rows ?? [], item)}
          />
          {approval}
        </RecordDialog>
      )
  }
  return (
    <>
      <div className='mb-4 flex flex-wrap gap-2'>
        {(['roles', 'menus', 'dictionaries'] as const).map((k) => (
          <Button
            key={k}
            variant={group === k ? 'default' : 'outline'}
            onClick={() => select(k)}
          >
            {titles[k]}
          </Button>
        ))}
      </div>
      {table(
        group,
        data[group as 'roles' | 'menus' | 'dictionaries'] ?? [],
        false
      )}
      {parent ? (
        <RecordDialog
          title={`${parent.name} · ${titles.items}`}
          close={() => {
            if (!editing && !review) open(undefined)
          }}
        >
          {table('items', parent.items ?? [], locked)}
          {editor}
        </RecordDialog>
      ) : (
        editor
      )}
    </>
  )
}

// 本地版本已包含完整配置，先匹配名称、类型，再按每页 20 条显示。
function AccessTable(props: {
  group: Group
  items: Item[]
  fixed: boolean
  writable: boolean
  open: (id: string) => void
  edit: (item: { row?: Item; permissions?: boolean }) => void
  remove: (item: Item) => void
}) {
  const { t } = useTranslation()
  const permissionLabel = usePermissionLabel()
  const [query, set] = useState('')
  const [kind, filter] = useState('')
  const [page, turn] = useState(1)
  const filtered = props.items.filter(
    (i) =>
      ('value' in i ? i.value : i.name)
        .toLowerCase()
        .includes(query.trim().toLowerCase()) &&
      (!kind ||
        ('type' in i &&
          i.type.toLowerCase().includes(kind.trim().toLowerCase())))
  )
  const current = Math.min(page, Math.max(1, Math.ceil(filtered.length / size)))
  const columns: Column<Item>[] = [
    ['#', (_, i) => (current - 1) * size + i + 1],
    [
      props.group === 'items' ? t('Data value') : t('Name'),
      (r) => ('value' in r ? r.value : r.name),
    ],
  ]
  if (props.group === 'menus') {
    columns.push(
      [t('Icon'), (r) => (r as Menu).icon],
      [t('Route'), (r) => (r as Menu).route],
      [
        t('Type'),
        (r) => ((r as Menu).type === 'menu' ? t('Menu') : t('Button')),
      ],
      [
        t('Status'),
        (r) => ((r as Menu).enabled ? t('Enabled') : t('Disabled')),
      ],
      [t('Permission'), (r) => permissionLabel((r as Menu).permission)]
    )
  }
  if (props.group === 'roles') {
    columns.push([
      t('Permissions'),
      (r) => (
        <div className='flex flex-wrap gap-x-3 gap-y-1'>
          {(r as Role).permissions?.map((p) => (
            <span key={p}>{permissionLabel(p)}</span>
          ))}
        </div>
      ),
    ])
  }
  if (props.group === 'items' || props.group === 'dictionaries') {
    columns.push(
      [t('Type'), (r) => ('value' in r ? r.id : (r as Dictionary).type)],
      [t('Remark'), (r) => (r as Dictionary).remark]
    )
  }
  if (props.group !== 'roles') {
    columns.push([t('Sort order'), (r) => (r as Menu).sort])
  }
  columns.push(
    [t('Created at'), (r) => canvasTime(r.created_at)],
    [
      t('Actions'),
      (r) => (
        <div className='flex flex-wrap gap-1'>
          {'items' in r && (
            <Button
              size='sm'
              variant='outline'
              onClick={() => props.open(r.id)}
            >
              {t('Dictionary items')}
            </Button>
          )}
          {props.writable && (
            <>
              <Button
                size='sm'
                variant='outline'
                onClick={() => props.edit({ row: r })}
              >
                {t('Edit')}
              </Button>
              {'permissions' in r && (
                <Button
                  size='sm'
                  variant='outline'
                  onClick={() => props.edit({ row: r, permissions: true })}
                >
                  {t('Permissions')}
                </Button>
              )}
              {!props.fixed && !('items' in r && sourceTypes.has(r.type)) && (
                <Button
                  size='sm'
                  variant='ghost'
                  className='text-destructive'
                  onClick={() => props.remove(r)}
                >
                  {t('Delete')}
                </Button>
              )}
            </>
          )}
        </div>
      ),
    ]
  )
  return (
    <section className='bg-card overflow-hidden rounded-xl border'>
      <div className='flex flex-wrap gap-2 border-b p-4'>
        <Input
          type='search'
          className='max-w-xs'
          aria-label={t('Name')}
          placeholder={t('Name')}
          value={query}
          onChange={(e) => {
            set(e.target.value)
            turn(1)
          }}
        />
        {props.group === 'dictionaries' && (
          <Input
            type='search'
            className='max-w-xs'
            aria-label={t('Type')}
            placeholder={t('Type')}
            value={kind}
            onChange={(e) => {
              filter(e.target.value)
              turn(1)
            }}
          />
        )}
        {props.writable && !props.fixed && (
          <Button className='ms-auto' onClick={() => props.edit({})}>
            {t('Add')}
          </Button>
        )}
      </div>
      <Rows
        items={filtered.slice((current - 1) * size, current * size)}
        columns={columns}
        empty={props.group === 'items' ? t('No data') : undefined}
      />
      <Pager total={filtered.length} page={current} turn={turn} />
    </section>
  )
}

// 内部标识由客户端生成且编辑时保持不变；来源字典只允许调整排序。
function AccessForm(props: {
  group: Group
  row?: Item
  locked: boolean
  permissions?: boolean
  onSubmit: (item: Item) => void
}) {
  const { t } = useTranslation()
  const permissionLabel = usePermissionLabel()
  const row = props.row
  const menu = row as Menu | undefined
  const role = row as Role | undefined
  const dict = row as Dictionary | undefined
  const item = row as DictionaryItem | undefined
  return (
    <form
      className={
        props.group === 'roles'
          ? 'grid gap-4 text-sm sm:[&>div]:col-span-2'
          : 'grid gap-4 text-sm sm:grid-cols-2'
      }
      onSubmit={(e) => {
        e.preventDefault()
        const data = new FormData(e.currentTarget)
        const read = (key: string) => String(data.get(key) ?? '').trim()
        const common = {
          id: row?.id ?? operationRequestId().replaceAll('-', '').slice(0, 16),
          created_at: row?.created_at ?? 0,
        }
        const order = { sort: Number(read('sort')), remark: read('remark') }
        const name = read('name')
        if (props.group === 'roles') {
          props.onSubmit({
            ...common,
            name,
            permissions:
              props.permissions || !row
                ? data.getAll('permissions').map(String)
                : (role?.permissions ?? []),
          })
        }
        if (props.group === 'menus') {
          props.onSubmit({
            ...common,
            name,
            sort: order.sort,
            route: read('route'),
            icon: read('icon'),
            permission: read('permission'),
            enabled: data.has('enabled'),
            type: read('type') === 'menu' ? 'menu' : 'button',
          })
        }
        if (props.group === 'dictionaries') {
          props.onSubmit({
            ...common,
            ...order,
            name,
            type: read('type'),
            items: dict?.items ?? [],
          })
        }
        if (props.group === 'items') {
          props.onSubmit({ ...common, ...order, value: read('value') })
        }
      }}
    >
      {props.group === 'items' ? (
        <Field
          label={t('Data value')}
          name='value'
          required
          readOnly={props.locked}
          defaultValue={item?.value}
        />
      ) : (
        <Field
          label={t('Name')}
          name='name'
          required
          readOnly={props.permissions}
          defaultValue={row && 'name' in row ? row.name : ''}
        />
      )}
      {props.group !== 'roles' && (
        <Field
          label={t('Sort order')}
          name='sort'
          type='number'
          min={0}
          required
          defaultValue={dict?.sort ?? 1}
        />
      )}
      {props.group === 'dictionaries' && (
        <Field
          label={t('Type')}
          name='type'
          required
          readOnly={!!dict && sourceTypes.has(dict.type)}
          defaultValue={dict?.type}
        />
      )}
      {(props.group === 'dictionaries' || props.group === 'items') && (
        <Field
          label={t('Remark')}
          name='remark'
          readOnly={props.locked}
          defaultValue={dict?.remark}
        />
      )}
      {props.group === 'menus' && (
        <>
          <Field label={t('Icon')} name='icon' defaultValue={menu?.icon} />
          <Field
            label={t('Route')}
            name='route'
            defaultValue={menu?.route}
            placeholder='/operation?tab=usage'
          />
          <label className='grid gap-2'>
            {t('Type')}
            <select
              name='type'
              className={selectClass}
              defaultValue={menu?.type}
            >
              <option value='menu'>{t('Menu')}</option>
              <option value='button'>{t('Button')}</option>
            </select>
          </label>
          <label className='grid gap-2'>
            {t('Permission')}
            <select
              name='permission'
              className={selectClass}
              defaultValue={menu?.permission}
            >
              {permissions.map((p) => (
                <option key={p} value={p}>
                  {permissionLabel(p)}
                </option>
              ))}
            </select>
          </label>
          <label className='flex items-center gap-2'>
            <input
              type='checkbox'
              name='enabled'
              defaultChecked={menu?.enabled ?? true}
            />
            {t('Enabled')}
          </label>
        </>
      )}
      {props.group === 'roles' && (props.permissions || !row) && (
        <fieldset className='grid gap-2 sm:col-span-2 sm:grid-cols-2 lg:grid-cols-4'>
          <legend className='mb-3 font-medium'>{t('Permissions')}</legend>
          {permissions.map((p) => (
            <label key={p} className='flex min-h-9 items-center gap-2'>
              <input
                type='checkbox'
                name='permissions'
                value={p}
                defaultChecked={role?.permissions?.includes(p)}
              />
              {permissionLabel(p)}
            </label>
          ))}
        </fieldset>
      )}
      <Button type='submit' className='justify-self-end sm:col-span-2'>
        {t('Review changes')}
      </Button>
    </form>
  )
}
