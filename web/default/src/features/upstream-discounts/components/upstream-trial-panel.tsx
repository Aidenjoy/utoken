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
import {
  Calculator,
  GraduationCap,
  NotebookPen,
  Plus,
  Settings2,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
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
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import {
  formatQuotaWithCurrency,
  getCurrencyDisplay,
  getCurrencyLabel,
} from '@/lib/currency'
import { formatTimestamp } from '@/lib/format'

import {
  getUpstreamTrialData,
  graduateUpstreamTrialChannel,
  saveUpstreamTrialPlan,
} from '../api'
import {
  datetimeLocalToTimestamp,
  displayAmountToQuota,
  formatUpstreamDiscountPercent,
  quotaToDisplayAmount,
  timestampToDatetimeLocal,
} from '../lib'
import type { UpstreamTrialEndCondition, UpstreamTrialPlan } from '../types'
import { RecalculateDialog } from './recalculate-dialog'
import { RetroGraduationDialog } from './retro-graduation-dialog'
import { UpstreamGraduationRecords } from './upstream-graduation-records'
import { UpstreamRebates } from './upstream-rebates'

// 测试渠道转正面板：渠道级测试计划（全部模型，手动/到期/额度三种结束条件）、
// 转正记录（可展开调整链、可编辑追加）、上游优惠/返利。优惠期内渠道全部模型
// 上游成本按 0 计；转正不写折扣，结束后按渠道配置的进货折扣计费。
// 额度按官方价上游成本金额累计（测试期实付恒 0）；转正只影响之后的请求，
// 已落库的调用日志金额绝不回溯改写。历史按模型计划只读兼容展示。

function endConditionLabel(
  condition: string,
  t: (key: string) => string
): string {
  switch (condition) {
    case 'manual':
      return t('Manual')
    case 'expire':
      return t('Expiry Time')
    case 'quota':
      return t('Test Quota')
    default:
      return condition
  }
}

function PlanDialog({
  channelId,
  plan,
  open,
  onOpenChange,
}: {
  channelId: number
  plan: UpstreamTrialPlan | null
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const display = getCurrencyDisplay()
  const [endCondition, setEndCondition] =
    useState<UpstreamTrialEndCondition>('manual')
  const [expireAt, setExpireAt] = useState('')
  const [quotaAmount, setQuotaAmount] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const openWithDefaults = (next: boolean) => {
    if (next) {
      setEndCondition(plan?.end_condition ?? 'manual')
      setExpireAt(
        plan && plan.expire_at > 0
          ? timestampToDatetimeLocal(plan.expire_at)
          : ''
      )
      setQuotaAmount(
        plan && plan.quota_limit > 0
          ? String(
              Math.round(
                quotaToDisplayAmount(plan.quota_limit, display) * 100
              ) / 100
            )
          : ''
      )
    }
    onOpenChange(next)
  }

  const expireTs = datetimeLocalToTimestamp(expireAt)
  const quotaValue = Number(quotaAmount)
  const conditionValid =
    endCondition === 'manual' ||
    (endCondition === 'expire' && expireTs > 0) ||
    (endCondition === 'quota' &&
      quotaAmount !== '' &&
      Number.isFinite(quotaValue) &&
      quotaValue > 0)
  const canSubmit = conditionValid && !submitting

  const submit = async () => {
    if (!canSubmit) return
    setSubmitting(true)
    try {
      const result = await saveUpstreamTrialPlan({
        channel_id: channelId,
        end_condition: endCondition,
        expire_at: endCondition === 'expire' ? expireTs : 0,
        quota_limit:
          endCondition === 'quota'
            ? displayAmountToQuota(quotaValue, display)
            : 0,
      })
      if (!result.success) {
        toast.error(result.message || t('Failed to save trial plan'))
        return
      }
      toast.success(t('Trial plan saved'))
      onOpenChange(false)
      void queryClient.invalidateQueries({
        queryKey: ['upstream-trial', channelId],
      })
    } catch (e: unknown) {
      toast.error(
        e instanceof Error ? e.message : t('Failed to save trial plan')
      )
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={openWithDefaults}>
      <DialogContent className='sm:max-w-[460px]'>
        <DialogHeader>
          <DialogTitle>
            {plan ? t('Edit Trial Plan') : t('Add Trial Plan')}
          </DialogTitle>
          <DialogDescription>
            {t(
              'Saving a plan again starts a new trial round and resets usage. Graduation applies to future requests only.'
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='space-y-4'>
          <div className='space-y-2'>
            <Label htmlFor='trial-plan-condition'>{t('End Condition')}</Label>
            <NativeSelect
              id='trial-plan-condition'
              className='w-full'
              value={endCondition}
              onChange={(e) =>
                setEndCondition(e.target.value as UpstreamTrialEndCondition)
              }
            >
              <NativeSelectOption value='manual'>
                {t('Manual')}
              </NativeSelectOption>
              <NativeSelectOption value='expire'>
                {t('Expiry Time')}
              </NativeSelectOption>
              <NativeSelectOption value='quota'>
                {t('Test Quota')}
              </NativeSelectOption>
            </NativeSelect>
          </div>
          {endCondition === 'expire' && (
            <div className='space-y-2'>
              <Label htmlFor='trial-plan-expire'>{t('Expire At')}</Label>
              <Input
                id='trial-plan-expire'
                type='datetime-local'
                value={expireAt}
                onChange={(e) => setExpireAt(e.target.value)}
              />
            </div>
          )}
          {endCondition === 'quota' && (
            <div className='space-y-2'>
              <Label htmlFor='trial-plan-quota'>
                {t('Quota Limit')} ({getCurrencyLabel()})
              </Label>
              <Input
                id='trial-plan-quota'
                type='number'
                min={0}
                step='any'
                value={quotaAmount}
                onChange={(e) => setQuotaAmount(e.target.value)}
              />
              <p className='text-muted-foreground text-xs'>
                {t(
                  'Test quota is measured by official-price upstream cost; the trial period itself costs 0.'
                )}
              </p>
            </div>
          )}
        </div>
        <DialogFooter>
          <Button
            variant='outline'
            onClick={() => onOpenChange(false)}
            disabled={submitting}
          >
            {t('Cancel')}
          </Button>
          <Button onClick={() => void submit()} disabled={!canSubmit}>
            {submitting ? t('Saving...') : t('Save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function GraduateDialog({
  channelId,
  open,
  onOpenChange,
}: {
  channelId: number
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [submitting, setSubmitting] = useState(false)

  const submit = async () => {
    if (submitting) return
    setSubmitting(true)
    try {
      const result = await graduateUpstreamTrialChannel(channelId)
      if (!result.success) {
        toast.error(result.message || t('Failed to graduate'))
        return
      }
      toast.success(t('Graduated successfully'))
      onOpenChange(false)
      void queryClient.invalidateQueries({
        queryKey: ['upstream-trial', channelId],
      })
    } catch (e: unknown) {
      toast.error(e instanceof Error ? e.message : t('Failed to graduate'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='sm:max-w-[420px]'>
        <DialogHeader>
          <DialogTitle>{t('Graduate Now')}</DialogTitle>
          <DialogDescription>
            {t(
              'Graduation ends all active trial plans on this channel. Future requests are billed at the configured channel discounts; historical logs are never rewritten.'
            )}
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button
            variant='outline'
            onClick={() => onOpenChange(false)}
            disabled={submitting}
          >
            {t('Cancel')}
          </Button>
          <Button onClick={() => void submit()} disabled={submitting}>
            {submitting ? t('Saving...') : t('Graduate')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function UpstreamTrialPanel({ channelId }: { channelId: number }) {
  const { t } = useTranslation()
  const [planDialogOpen, setPlanDialogOpen] = useState(false)
  const [editingPlan, setEditingPlan] = useState<UpstreamTrialPlan | null>(null)
  const [graduateDialogOpen, setGraduateDialogOpen] = useState(false)
  const [retroDialogOpen, setRetroDialogOpen] = useState(false)
  const [recalcDialogOpen, setRecalcDialogOpen] = useState(false)

  const { data, isLoading } = useQuery({
    queryKey: ['upstream-trial', channelId],
    queryFn: async () => {
      const result = await getUpstreamTrialData(channelId)
      if (!result.success || !result.data) {
        throw new Error(result.message || t('Failed to load trial data'))
      }
      return result.data
    },
    enabled: Number.isInteger(channelId) && channelId > 0,
    retry: false,
  })

  if (isLoading || !data) {
    return <p className='text-muted-foreground text-xs'>{t('Loading')}</p>
  }

  // 渠道级计划（model_name 空串）唯一；历史按模型计划只读兼容展示。
  const channelPlan = data.plans.find((plan) => plan.model_name === '') ?? null
  const legacyPlans = data.plans.filter((plan) => plan.model_name !== '')
  const hasActivePlan = data.plans.some((plan) => plan.status === 'active')

  return (
    <div className='space-y-6'>
      <section className='space-y-2'>
        <div className='flex items-center justify-between'>
          <h3 className='text-sm font-medium'>{t('Trial Plans')}</h3>
          <div className='flex items-center gap-1'>
            <Button
              variant='outline'
              size='sm'
              className='h-7 px-2 text-xs'
              disabled={!hasActivePlan}
              onClick={() => setGraduateDialogOpen(true)}
            >
              <GraduationCap className='size-3.5' />
              {t('Graduate Now')}
            </Button>
            <Button
              variant='outline'
              size='sm'
              className='h-7 px-2 text-xs'
              onClick={() => {
                setEditingPlan(null)
                setPlanDialogOpen(true)
              }}
            >
              <Plus className='size-3.5' />
              {t('Add Trial Plan')}
            </Button>
          </div>
        </div>
        <p className='text-muted-foreground text-xs'>
          {t(
            'Trial plans cover all models on this channel. Upstream cost is 0 during the trial; after graduation, billing falls back to the configured channel discounts.'
          )}
        </p>
        {channelPlan ? (
          <div className='flex flex-wrap items-center gap-2 rounded-lg border p-3 text-sm'>
            <span className='text-xs font-medium'>{t('All Models')}</span>
            {channelPlan.status === 'active' ? (
              <>
                <StatusBadge
                  label={endConditionLabel(channelPlan.end_condition, t)}
                  variant='info'
                  size='sm'
                  copyable={false}
                />
                <span className='text-muted-foreground text-xs'>
                  {channelPlan.end_condition === 'expire' &&
                    `${t('Expire At')}: ${formatTimestamp(channelPlan.expire_at)}`}
                  {channelPlan.end_condition === 'quota' &&
                    `${formatQuotaWithCurrency(channelPlan.quota_used)} / ${formatQuotaWithCurrency(channelPlan.quota_limit)}`}
                  {channelPlan.end_condition === 'manual' &&
                    `${t('Quota Used')}: ${formatQuotaWithCurrency(channelPlan.quota_used)}`}
                </span>
              </>
            ) : (
              <>
                <StatusBadge
                  label={t('Graduated')}
                  variant='neutral'
                  size='sm'
                  copyable={false}
                />
                {channelPlan.graduated_at > 0 && (
                  <span className='text-muted-foreground text-xs'>
                    {formatTimestamp(channelPlan.graduated_at)}
                  </span>
                )}
              </>
            )}
            <div className='ml-auto flex items-center gap-1'>
              <Button
                variant='ghost'
                size='sm'
                className='h-7 px-2 text-xs'
                onClick={() => {
                  setEditingPlan(channelPlan)
                  setPlanDialogOpen(true)
                }}
              >
                <Settings2 className='size-3.5' />
                {t('Edit')}
              </Button>
            </div>
          </div>
        ) : (
          <p className='text-muted-foreground text-xs'>{t('No trial plan')}</p>
        )}
        {legacyPlans.length > 0 && (
          <div className='space-y-2'>
            <h4 className='text-muted-foreground text-xs font-medium'>
              {t('Historical per-model plans')}
            </h4>
            <ul className='space-y-2'>
              {legacyPlans.map((plan) => (
                <li
                  key={plan.id}
                  className='flex flex-wrap items-center gap-2 rounded-lg border p-3 text-sm'
                >
                  <span className='font-mono text-xs'>{plan.model_name}</span>
                  <StatusBadge
                    label={
                      plan.status === 'active'
                        ? endConditionLabel(plan.end_condition, t)
                        : t('Graduated')
                    }
                    variant={plan.status === 'active' ? 'info' : 'neutral'}
                    size='sm'
                    copyable={false}
                  />
                  <span className='text-muted-foreground text-xs'>
                    {t('Graduate Discount')}:{' '}
                    {formatUpstreamDiscountPercent(plan.graduate_discount)}
                  </span>
                </li>
              ))}
            </ul>
          </div>
        )}
      </section>

      <section className='space-y-2'>
        <div className='flex items-center justify-between'>
          <h3 className='text-sm font-medium'>{t('Graduation Records')}</h3>
          <div className='flex items-center gap-1'>
            <Button
              variant='outline'
              size='sm'
              className='h-7 px-2 text-xs'
              onClick={() => setRetroDialogOpen(true)}
            >
              <NotebookPen className='size-3.5' />
              {t('Retro Entry')}
            </Button>
            <Button
              variant='outline'
              size='sm'
              className='h-7 px-2 text-xs'
              onClick={() => setRecalcDialogOpen(true)}
            >
              <Calculator className='size-3.5' />
              {t('Recalculate Data')}
            </Button>
          </div>
        </div>
        <UpstreamGraduationRecords records={data.graduations} />
      </section>

      <section className='space-y-2'>
        <h3 className='text-sm font-medium'>{t('Upstream Rebates')}</h3>
        <UpstreamRebates channelId={channelId} rebates={data.rebates} />
      </section>

      <PlanDialog
        channelId={channelId}
        plan={editingPlan}
        open={planDialogOpen}
        onOpenChange={setPlanDialogOpen}
      />
      <GraduateDialog
        channelId={channelId}
        open={graduateDialogOpen}
        onOpenChange={setGraduateDialogOpen}
      />
      <RetroGraduationDialog
        channelId={channelId}
        open={retroDialogOpen}
        onOpenChange={setRetroDialogOpen}
      />
      <RecalculateDialog
        channelId={channelId}
        open={recalcDialogOpen}
        onOpenChange={setRecalcDialogOpen}
      />
    </div>
  )
}
