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
  getUpstreamDiscounts,
  getUpstreamTrialData,
  graduateUpstreamTrialModel,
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

// 测试渠道转正面板：计划（手动/到期/额度三种结束条件，渠道×模型粒度）、
// 转正记录（可展开调整链、可编辑追加）、上游优惠/返利。
// 额度按官方价上游成本金额累计（测试期实付恒 0）；转正只影响之后的请求，
// 已落库的调用日志金额绝不回溯改写。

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
  models,
  plan,
  open,
  onOpenChange,
}: {
  channelId: number
  models: string[]
  plan: UpstreamTrialPlan | null
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const display = getCurrencyDisplay()
  const [model, setModel] = useState('')
  const [endCondition, setEndCondition] =
    useState<UpstreamTrialEndCondition>('manual')
  const [expireAt, setExpireAt] = useState('')
  const [quotaAmount, setQuotaAmount] = useState('')
  const [percent, setPercent] = useState('100')
  const [submitting, setSubmitting] = useState(false)

  const openWithDefaults = (next: boolean) => {
    if (next) {
      setModel(plan?.model_name ?? models[0] ?? '')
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
      setPercent(
        plan ? String(Math.round(plan.graduate_discount * 10000) / 100) : '100'
      )
    }
    onOpenChange(next)
  }

  const expireTs = datetimeLocalToTimestamp(expireAt)
  const quotaValue = Number(quotaAmount)
  const percentValue = Number(percent)
  const conditionValid =
    endCondition === 'manual' ||
    (endCondition === 'expire' && expireTs > 0) ||
    (endCondition === 'quota' &&
      quotaAmount !== '' &&
      Number.isFinite(quotaValue) &&
      quotaValue > 0)
  const percentValid =
    percent !== '' &&
    Number.isFinite(percentValue) &&
    percentValue > 0 &&
    percentValue <= 100
  const canSubmit =
    model !== '' && conditionValid && percentValid && !submitting

  const submit = async () => {
    if (!canSubmit) return
    setSubmitting(true)
    try {
      const result = await saveUpstreamTrialPlan({
        channel_id: channelId,
        model_name: model,
        end_condition: endCondition,
        expire_at: endCondition === 'expire' ? expireTs : 0,
        quota_limit:
          endCondition === 'quota'
            ? displayAmountToQuota(quotaValue, display)
            : 0,
        graduate_discount: percentValue / 100,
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
            <Label htmlFor='trial-plan-model'>{t('Model')}</Label>
            <NativeSelect
              id='trial-plan-model'
              className='w-full'
              value={model}
              disabled={plan !== null}
              onChange={(e) => setModel(e.target.value)}
            >
              {models.map((name) => (
                <NativeSelectOption key={name} value={name}>
                  {name}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </div>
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
          <div className='space-y-2'>
            <Label htmlFor='trial-plan-percent'>{t('Graduate Discount')}</Label>
            <div className='flex items-center gap-2'>
              <Input
                id='trial-plan-percent'
                type='number'
                min={0}
                max={100}
                step='any'
                value={percent}
                onChange={(e) => setPercent(e.target.value)}
              />
              <span className='text-muted-foreground text-sm'>%</span>
            </div>
            {!percentValid && percent !== '' && (
              <p className='text-destructive text-xs'>
                {t('Discount must be between 0% (exclusive) and 100%')}
              </p>
            )}
          </div>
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
  modelName,
  defaultPercent,
  open,
  onOpenChange,
}: {
  channelId: number
  modelName: string
  defaultPercent: number
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [percent, setPercent] = useState('100')
  const [submitting, setSubmitting] = useState(false)

  const openWithDefaults = (next: boolean) => {
    if (next) {
      setPercent(String(Math.round(defaultPercent * 10000) / 100))
    }
    onOpenChange(next)
  }

  const percentValue = Number(percent)
  const percentValid =
    percent !== '' &&
    Number.isFinite(percentValue) &&
    percentValue > 0 &&
    percentValue <= 100

  const submit = async () => {
    if (!percentValid || submitting) return
    setSubmitting(true)
    try {
      const result = await graduateUpstreamTrialModel(
        channelId,
        modelName,
        percentValue / 100
      )
      if (!result.success) {
        toast.error(result.message || t('Failed to graduate'))
        return
      }
      toast.success(t('Graduated successfully'))
      onOpenChange(false)
      void queryClient.invalidateQueries({
        queryKey: ['upstream-trial', channelId],
      })
      void queryClient.invalidateQueries({
        queryKey: ['upstream-discounts', channelId],
      })
      void queryClient.invalidateQueries({
        queryKey: ['upstream-discounts-status'],
      })
    } catch (e: unknown) {
      toast.error(e instanceof Error ? e.message : t('Failed to graduate'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={openWithDefaults}>
      <DialogContent className='sm:max-w-[420px]'>
        <DialogHeader>
          <DialogTitle>{t('Graduate Now')}</DialogTitle>
          <DialogDescription>
            {t(
              'Graduation applies to future requests only; historical logs are never rewritten.'
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='space-y-2'>
          <Label htmlFor='graduate-percent'>
            {t('Discount After')} ·{' '}
            <span className='font-mono'>{modelName}</span>
          </Label>
          <div className='flex items-center gap-2'>
            <Input
              id='graduate-percent'
              type='number'
              min={0}
              max={100}
              step='any'
              value={percent}
              onChange={(e) => setPercent(e.target.value)}
            />
            <span className='text-muted-foreground text-sm'>%</span>
          </div>
          {!percentValid && percent !== '' && (
            <p className='text-destructive text-xs'>
              {t('Discount must be between 0% (exclusive) and 100%')}
            </p>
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
          <Button
            onClick={() => void submit()}
            disabled={!percentValid || submitting}
          >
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
  const [graduating, setGraduating] = useState<{
    model: string
    percent: number
  } | null>(null)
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

  // 与配置页共享 query key：保存折扣/转正后的失效广播同步刷新这里。
  const { data: discountData } = useQuery({
    queryKey: ['upstream-discounts', channelId],
    queryFn: async () => {
      const result = await getUpstreamDiscounts(channelId)
      if (!result.success || !result.data) {
        throw new Error(
          result.message || t('Failed to load upstream discounts')
        )
      }
      return result.data
    },
    enabled: Number.isInteger(channelId) && channelId > 0,
    retry: false,
  })

  if (isLoading || !data) {
    return <p className='text-muted-foreground text-xs'>{t('Loading')}</p>
  }

  const discounts = discountData?.discounts ?? {}
  // 测试中的模型 = 已保存折扣显式为 0；计划候选 = 全部已配置模型。
  const trialModels = Object.keys(discounts)
    .filter((model) => discounts[model] === 0)
    .sort((a, b) => a.localeCompare(b))
  const configuredModels = Object.keys(discounts).sort((a, b) =>
    a.localeCompare(b)
  )
  const planByModel = new Map(data.plans.map((plan) => [plan.model_name, plan]))
  // 补录候选 = 已转商（折扣非 0）且无生效测试计划的模型。
  const commercialModels = configuredModels.filter(
    (model) =>
      discounts[model] > 0 && planByModel.get(model)?.status !== 'active'
  )

  return (
    <div className='space-y-6'>
      <section className='space-y-2'>
        <div className='flex items-center justify-between'>
          <h3 className='text-sm font-medium'>{t('Trial Plans')}</h3>
          <Button
            variant='outline'
            size='sm'
            className='h-7 px-2 text-xs'
            disabled={configuredModels.length === 0}
            onClick={() => {
              setEditingPlan(null)
              setPlanDialogOpen(true)
            }}
          >
            <Plus className='size-3.5' />
            {t('Add Trial Plan')}
          </Button>
        </div>
        <p className='text-muted-foreground text-xs'>
          {t(
            'Test quota is measured by official-price upstream cost; the trial period itself costs 0.'
          )}
        </p>
        {trialModels.length === 0 ? (
          <p className='text-muted-foreground text-xs'>
            {t('No models in trial (set a model discount to 0% first)')}
          </p>
        ) : (
          <ul className='space-y-2'>
            {trialModels.map((model) => {
              const plan = planByModel.get(model)
              const active = plan?.status === 'active'
              return (
                <li
                  key={model}
                  className='flex flex-wrap items-center gap-2 rounded-lg border p-3 text-sm'
                >
                  <span className='font-mono text-xs'>{model}</span>
                  {active && plan ? (
                    <>
                      <StatusBadge
                        label={endConditionLabel(plan.end_condition, t)}
                        variant='info'
                        size='sm'
                        copyable={false}
                      />
                      <span className='text-muted-foreground text-xs'>
                        {plan.end_condition === 'expire' &&
                          `${t('Expire At')}: ${formatTimestamp(plan.expire_at)}`}
                        {plan.end_condition === 'quota' &&
                          `${formatQuotaWithCurrency(plan.quota_used)} / ${formatQuotaWithCurrency(plan.quota_limit)}`}
                        {plan.end_condition === 'manual' &&
                          `${t('Quota Used')}: ${formatQuotaWithCurrency(plan.quota_used)}`}
                      </span>
                      <span className='text-muted-foreground text-xs'>
                        {t('Graduate Discount')}:{' '}
                        {formatUpstreamDiscountPercent(plan.graduate_discount)}
                      </span>
                    </>
                  ) : (
                    <span className='text-muted-foreground text-xs'>
                      {t('No trial plan')}
                    </span>
                  )}
                  <div className='ml-auto flex items-center gap-1'>
                    <Button
                      variant='ghost'
                      size='sm'
                      className='h-7 px-2 text-xs'
                      onClick={() => {
                        setEditingPlan(active && plan ? plan : null)
                        setPlanDialogOpen(true)
                      }}
                    >
                      <Settings2 className='size-3.5' />
                      {active && plan ? t('Edit') : t('Add Trial Plan')}
                    </Button>
                    <Button
                      variant='outline'
                      size='sm'
                      className='h-7 px-2 text-xs'
                      onClick={() =>
                        setGraduating({
                          model,
                          percent: plan?.graduate_discount ?? 1,
                        })
                      }
                    >
                      <GraduationCap className='size-3.5' />
                      {t('Graduate Now')}
                    </Button>
                  </div>
                </li>
              )
            })}
          </ul>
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
              disabled={commercialModels.length === 0}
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
        models={configuredModels}
        plan={editingPlan}
        open={planDialogOpen}
        onOpenChange={setPlanDialogOpen}
      />
      {graduating && (
        <GraduateDialog
          channelId={channelId}
          modelName={graduating.model}
          defaultPercent={graduating.percent}
          open={graduating !== null}
          onOpenChange={(open) => {
            if (!open) setGraduating(null)
          }}
        />
      )}
      <RetroGraduationDialog
        channelId={channelId}
        models={commercialModels}
        discounts={discounts}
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
