/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Loader2, Search } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { searchUsers } from '@/features/users/api'
import type { User } from '@/features/users/types'

import { createAgent, listServableModels, updateAgent } from '../api'
import { AGENT_MENU_KEYS, AGENT_STATUS, type Agent } from '../types'

type Props = {
  open: boolean
  agent: Agent | null
  onOpenChange: (open: boolean) => void
}

// 后端把折扣存成 (0,1] 的小数并保留 4 位，UI 以百分比输入/展示（80 → 0.8）。
// 与管理员的按模型折扣编辑器共用同一套换算，避免两处出现不同的精度口径。
const MIN_PERCENT = 0.1
const MAX_PERCENT = 100
const PERCENT_STEP = 0.1
const RATIO_PRECISION = 10000

interface AuthorizationRow {
  /** 稳定的行 id，避免用模型名当 key */
  id: string
  model: string
  percent: string
  /** 勾选即授权该模型；未勾选的行不提交，代理商名下用户也就调不到它 */
  authorized: boolean
}

let rowSeq = 0
function nextRowId(): string {
  rowSeq += 1
  return `agent-auth-row-${rowSeq}`
}

function ratioToPercent(ratio: number): string {
  const percent = ratio * 100
  return String(Math.round(percent * 100) / 100)
}

/**
 * Render the billing multiplier a floor percentage maps to (80 → ×0.8),
 * trimming the floating-point tail so 0.85 never shows as 0.8500000000000001.
 */
function formatMultiplier(ratio: number): string {
  return String(Math.round(ratio * RATIO_PRECISION) / RATIO_PRECISION)
}

interface UserIdentityFields {
  username?: string
  display_name?: string
  email?: string
}

/**
 * 用户名为主、昵称与邮箱为辅的单行展示：昵称允许重复，只展示昵称时同名用户
 * 根本无从区分，用户名才是唯一标识。与用户列表列的呈现口径一致。
 */
function UserIdentity(props: { user: UserIdentityFields }) {
  const { user } = props
  return (
    <>
      <span className='font-medium'>{user.username || '-'}</span>
      {user.display_name && user.display_name !== user.username ? (
        <span className='text-muted-foreground ml-2 text-xs'>
          {user.display_name}
        </span>
      ) : null}
      {user.email ? (
        <span className='text-muted-foreground ml-2 text-xs'>{user.email}</span>
      ) : null}
    </>
  )
}

/**
 * Promote a registered user to reseller (create) or edit an existing reseller's
 * model authorization / status / remark.
 *
 * Each row authorizes one exact model and sets the deepest discount the agent
 * may grant for it: a floor of 80% lets the agent price that model anywhere in
 * [80%, 100%] for each of their members. The authorized model list doubles as
 * the allowlist for every user bound to the agent — models left out simply
 * cannot be called by those users, so at least one row is required.
 *
 * Rows are the platform's online models with fixed labels: a model name can
 * never be re-picked by a stray click, and offline models drop out of the list
 * on their own. Authorization is a per-row checkbox instead of add/delete.
 */
export function SetAgentDialog({ open, agent, onOpenChange }: Props) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const isEdit = agent !== null

  const [keyword, setKeyword] = useState('')
  const [results, setResults] = useState<User[]>([])
  const [searching, setSearching] = useState(false)
  const [selected, setSelected] = useState<User | null>(null)
  const [rows, setRows] = useState<AuthorizationRow[]>([])
  const [modelSearch, setModelSearch] = useState('')
  const [status, setStatus] = useState<number>(AGENT_STATUS.ENABLED)
  const [remark, setRemark] = useState('')
  const [menuKeys, setMenuKeys] = useState<string[]>([])
  const [isSubmitting, setIsSubmitting] = useState(false)

  // 行目录取全平台在线模型（/api/agent/admin/models），不按调用者分组过滤。
  const servable = useQuery({
    queryKey: ['agent-servable-models'],
    queryFn: listServableModels,
    staleTime: 60 * 1000,
    enabled: open,
  })

  // 每次打开只铺一次行：模型清单是异步查询，若每次数据到达都重建行，
  // 会覆盖管理员在加载间隙已做的勾选与下限调整。
  const initializedRef = useRef(false)
  useEffect(() => {
    if (!open) {
      initializedRef.current = false
      return
    }
    setSelected(null)
    setKeyword('')
    setResults([])
    setModelSearch('')
    if (agent) {
      setStatus(agent.status)
      setRemark(agent.remark ?? '')
      setMenuKeys(agent.menu_visibility ?? [])
    } else {
      setStatus(AGENT_STATUS.ENABLED)
      setRemark('')
      setMenuKeys([])
    }
    if (initializedRef.current || servable.isPending) return
    const models = servable.data?.data ?? []
    if (models.length === 0) return
    // 编辑时只有已授权模型默认勾选；新建时沿用「全部授权、下限 100%」的既有口径。
    const floors = agent?.model_discounts ?? {}
    const names = new Set(models)
    for (const model of Object.keys(floors)) names.add(model)
    setRows(
      [...names]
        .sort((a, b) => a.localeCompare(b))
        .map((model) => {
          const ratio = floors[model]
          return {
            id: nextRowId(),
            model,
            percent:
              typeof ratio === 'number' && ratio > 0
                ? ratioToPercent(ratio)
                : String(MAX_PERCENT),
            authorized: agent ? typeof ratio === 'number' : true,
          }
        })
    )
    initializedRef.current = true
  }, [open, agent, servable.data, servable.isPending])

  // Debounced user search (create mode only).
  useEffect(() => {
    if (isEdit || !open) return
    const kw = keyword.trim()
    if (kw === '') {
      setResults([])
      setSearching(false)
      return
    }
    let cancelled = false
    setSearching(true)
    const timer = setTimeout(async () => {
      const res = await searchUsers({ keyword: kw, p: 1, page_size: 10 })
      if (cancelled) return
      setResults(res.success ? (res.data?.items ?? []) : [])
      setSearching(false)
    }, 350)
    return () => {
      cancelled = true
      clearTimeout(timer)
    }
  }, [keyword, isEdit, open])

  const updateRow = (id: string, patch: Partial<AuthorizationRow>) => {
    setRows((prev) =>
      prev.map((row) => (row.id === id ? { ...row, ...patch } : row))
    )
  }

  // 逐个开/关代理商可见菜单；menuKeys 为空时全部隐藏（默认）。
  const setMenuKey = (key: string, visible: boolean) => {
    setMenuKeys((prev) => {
      if (!visible) return prev.filter((item) => item !== key)
      return prev.includes(key) ? prev : [...prev, key]
    })
  }

  // 校验与后端 common.NormalizeAgentModelFloors 对齐，但错误就地提示而不是等 400。
  // 只校验已授权行：未勾选的行不提交，其下限填什么都不影响保存。
  const authorizedRows = rows.filter((row) => row.authorized)
  // 搜索只影响展示，被过滤掉的行仍按当前勾选状态提交
  const modelKeyword = modelSearch.trim().toLowerCase()
  const visibleRows = modelKeyword
    ? rows.filter((row) => row.model.toLowerCase().includes(modelKeyword))
    : rows
  let validationError = ''
  if (authorizedRows.length === 0) {
    validationError = t('Authorize at least one model')
  }
  for (const row of authorizedRows) {
    if (validationError) break
    const percent = Number.parseFloat(row.percent)
    if (
      row.percent.trim() === '' ||
      !Number.isFinite(percent) ||
      percent < MIN_PERCENT ||
      percent > MAX_PERCENT
    ) {
      validationError = t('Discount must be between {{min}} and {{max}}', {
        min: MIN_PERCENT,
        max: MAX_PERCENT,
      })
      break
    }
  }
  const isValid = validationError === ''
  const canSubmit = isValid && (isEdit || selected !== null)

  const submit = async () => {
    if (!canSubmit) return
    setIsSubmitting(true)
    try {
      const modelDiscounts: Record<string, number> = {}
      // 100% 也要提交：授权清单同时是白名单，丢键等于取消授权而不是「无折扣」。
      for (const row of authorizedRows) {
        const percent = Number.parseFloat(row.percent)
        // 百分比 → 小数，按后端精度四舍五入到 4 位，避免 0.8500000000000001 之类的浮点尾巴
        modelDiscounts[row.model.trim()] =
          Math.round((percent / 100) * RATIO_PRECISION) / RATIO_PRECISION
      }
      if (isEdit && agent) {
        const res = await updateAgent(agent.id, {
          model_discounts: modelDiscounts,
          status,
          remark: remark.trim(),
          menu_visibility: menuKeys,
        })
        if (!res.success) {
          toast.error(res.message || t('Failed to save'))
          return
        }
        toast.success(t('Agent updated'))
      } else if (selected) {
        const res = await createAgent({
          user_id: selected.id,
          model_discounts: modelDiscounts,
          remark: remark.trim(),
          menu_visibility: menuKeys,
        })
        if (!res.success) {
          toast.error(res.message || t('Failed to create'))
          return
        }
        toast.success(t('Agent created'))
      }
      onOpenChange(false)
      void queryClient.invalidateQueries({ queryKey: ['agents'] })
    } finally {
      setIsSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {/* 表单区（授权模型行、菜单开关等）在模型多时会远超视口高度：整体限高并只让
          中间表单区滚动，头部与底部确定/取消按钮保持常驻可见。 */}
      <DialogContent className='flex max-h-[85dvh] flex-col sm:max-w-[640px]'>
        <DialogHeader className='shrink-0'>
          <DialogTitle>
            {isEdit ? t('Edit Agent') : t('Promote User to Agent')}
          </DialogTitle>
          <DialogDescription>
            {t(
              'Manage the models this agent may resell and the deepest discount allowed for each. Members can only call these models.'
            )}
          </DialogDescription>
        </DialogHeader>

        <div className='min-h-0 space-y-4 overflow-y-auto pr-1'>
          {isEdit ? (
            <div className='space-y-2'>
              <Label>{t('User')}</Label>
              <div className='bg-muted/50 rounded-md px-3 py-2 text-sm'>
                <UserIdentity user={agent ?? {}} />
              </div>
            </div>
          ) : (
            <div className='space-y-2'>
              <Label>{t('User')}</Label>
              {selected ? (
                <div className='bg-muted/50 flex items-center justify-between rounded-md px-3 py-2 text-sm'>
                  <span className='min-w-0 truncate'>
                    <UserIdentity user={selected} />
                  </span>
                  <Button
                    type='button'
                    variant='ghost'
                    size='sm'
                    onClick={() => {
                      setSelected(null)
                      setKeyword('')
                    }}
                  >
                    {t('Change')}
                  </Button>
                </div>
              ) : (
                <>
                  <Input
                    placeholder={t('Search by username or email...')}
                    value={keyword}
                    onChange={(event) => setKeyword(event.target.value)}
                  />
                  {searching ? (
                    <div className='text-muted-foreground flex items-center gap-2 text-xs'>
                      <Loader2 className='h-3 w-3 animate-spin' />
                      {t('Searching...')}
                    </div>
                  ) : null}
                  {results.length > 0 ? (
                    <ul className='border-input max-h-[160px] overflow-y-auto rounded-md border'>
                      {results.map((user) => (
                        <li key={user.id}>
                          <button
                            type='button'
                            className='hover:bg-accent flex w-full items-center gap-2 px-3 py-2 text-left text-sm'
                            onClick={() => {
                              setSelected(user)
                              setResults([])
                              setKeyword('')
                            }}
                          >
                            <Check className='size-4 shrink-0 opacity-0' />
                            <span className='min-w-0 flex-1 truncate'>
                              <UserIdentity user={user} />
                            </span>
                          </button>
                        </li>
                      ))}
                    </ul>
                  ) : null}
                </>
              )}
            </div>
          )}

          <div className='space-y-2'>
            <Label>{t('Authorized Models')}</Label>

            {servable.isPending && (
              <div className='text-muted-foreground py-6 text-center text-sm'>
                {t('Loading...')}
              </div>
            )}

            {rows.length > 0 && (
              <>
                <div className='relative'>
                  <Search
                    size={16}
                    className='text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2'
                  />
                  <Input
                    value={modelSearch}
                    onChange={(event) => setModelSearch(event.target.value)}
                    placeholder={t('Search models...')}
                    className='pl-8'
                    aria-label={t('Search models...')}
                  />
                </div>
                <div className='text-muted-foreground flex items-center gap-2 px-1 text-xs'>
                  <span className='w-5' />
                  <span className='flex-1'>{t('Model name')}</span>
                  <span className='w-28 text-right'>{t('Floor (%)')}</span>
                  <span className='w-16 text-right'>{t('Multiplier')}</span>
                </div>
                <div className='max-h-[360px] space-y-2 overflow-y-auto pr-1'>
                  {visibleRows.length === 0 ? (
                    <div className='text-muted-foreground py-6 text-center text-sm'>
                      {t('No matching model')}
                    </div>
                  ) : (
                    visibleRows.map((row) => {
                      const percent = Number.parseFloat(row.percent)
                      const ratio = Number.isFinite(percent)
                        ? percent / 100
                        : null
                      const isValidPercent =
                        ratio != null && ratio > 0 && ratio <= 1
                      return (
                        <div key={row.id} className='flex items-center gap-2'>
                          <Checkbox
                            checked={row.authorized}
                            onCheckedChange={(checked) =>
                              updateRow(row.id, {
                                authorized: checked === true,
                              })
                            }
                            aria-label={t('Authorize')}
                            className='shrink-0'
                          />
                          <span className='flex-1 font-mono text-sm break-all'>
                            {row.model}
                          </span>
                          <div className='flex w-28 items-center gap-1'>
                            <Input
                              type='number'
                              min={MIN_PERCENT}
                              max={MAX_PERCENT}
                              step={PERCENT_STEP}
                              value={row.percent}
                              disabled={!row.authorized}
                              onChange={(event) =>
                                updateRow(row.id, {
                                  percent: event.target.value,
                                })
                              }
                              className='text-right font-mono'
                              aria-label={t('Floor (%)')}
                            />
                            <span className='text-muted-foreground text-sm'>
                              %
                            </span>
                          </div>
                          <span className='text-muted-foreground w-16 text-right font-mono text-xs tabular-nums'>
                            {isValidPercent
                              ? `×${formatMultiplier(ratio)}`
                              : '-'}
                          </span>
                        </div>
                      )
                    })
                  )}
                </div>
              </>
            )}

            {servable.isError && (
              <p className='text-destructive flex items-center gap-2 text-xs'>
                {t('Failed to load models')}
                <Button
                  type='button'
                  variant='link'
                  size='sm'
                  className='h-auto px-1 py-0 text-xs'
                  onClick={() => void servable.refetch()}
                >
                  {t('Retry')}
                </Button>
              </p>
            )}
            {!servable.isError && servable.data?.data?.length === 0 && (
              <p className='text-muted-foreground text-xs'>
                {t('No enabled models')}
              </p>
            )}

            <p className='text-muted-foreground text-xs'>
              {t(
                'The floor is the deepest discount the agent may grant: 80% lets them price the model anywhere from 80% to 100% per member.'
              )}
            </p>
          </div>

          {isEdit ? (
            <div className='space-y-2'>
              <Label>{t('Status')}</Label>
              <div className='flex gap-2'>
                <Button
                  type='button'
                  variant={
                    status === AGENT_STATUS.ENABLED ? 'default' : 'outline'
                  }
                  size='sm'
                  onClick={() => setStatus(AGENT_STATUS.ENABLED)}
                >
                  {t('Enabled')}
                </Button>
                <Button
                  type='button'
                  variant={
                    status === AGENT_STATUS.DISABLED ? 'default' : 'outline'
                  }
                  size='sm'
                  onClick={() => setStatus(AGENT_STATUS.DISABLED)}
                >
                  {t('Disabled')}
                </Button>
              </div>
              <p className='text-muted-foreground text-xs'>
                {t(
                  'Disabling only locks the agent out of their own console; their members keep calling the authorized models.'
                )}
              </p>
            </div>
          ) : null}

          <div className='space-y-2'>
            <Label>{t('Remark')}</Label>
            <Textarea
              rows={2}
              maxLength={255}
              placeholder={t('Optional remark')}
              value={remark}
              onChange={(event) => setRemark(event.target.value)}
            />
          </div>

          <div className='space-y-2'>
            <Label>{t('Menu Settings')}</Label>
            <p className='text-muted-foreground text-xs'>
              {t(
                'Menus shown in the agent sidebar. Everything is hidden by default; enable only what this agent needs.'
              )}
            </p>
            <div className='grid gap-2 sm:grid-cols-2'>
              {AGENT_MENU_KEYS.map((menu) => (
                <label
                  key={menu.key}
                  className='border-input bg-muted/20 flex cursor-pointer items-center justify-between gap-3 rounded-md border px-3 py-2'
                >
                  <span className='min-w-0 truncate text-sm'>
                    {t(menu.labelKey)}
                  </span>
                  <Switch
                    checked={menuKeys.includes(menu.key)}
                    onCheckedChange={(checked) =>
                      setMenuKey(menu.key, checked === true)
                    }
                  />
                </label>
              ))}
            </div>
          </div>

          {validationError ? (
            <p className='text-destructive text-xs'>{validationError}</p>
          ) : null}
        </div>

        <DialogFooter className='shrink-0'>
          <Button
            variant='outline'
            disabled={isSubmitting}
            onClick={() => onOpenChange(false)}
          >
            {t('Cancel')}
          </Button>
          <Button
            disabled={isSubmitting || !canSubmit}
            onClick={() => void submit()}
          >
            {isSubmitting ? t('Saving...') : t('Confirm')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
