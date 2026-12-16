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
import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

import { DateTimePicker } from '@/components/datetime-picker'
import {
  SideDrawerSection,
  sideDrawerContentClassName,
  sideDrawerFooterClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
} from '@/components/drawer-layout'
import { MultiSelect, type Option } from '@/components/multi-select'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Textarea } from '@/components/ui/textarea'
import { getPricing } from '@/features/pricing/api'
import { getUsers, searchUsers } from '@/features/users/api'
import { useDebounce } from '@/hooks'
import { getCurrencyDisplay, getCurrencyLabel } from '@/lib/currency'
import { parseQuotaFromDollars } from '@/lib/format'

import { createCoupons } from '../api'
import { COUPON_VALIDATION } from '../constants'

interface CouponGrantDrawerProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** When set, the drawer grants to this single user and hides the picker. */
  fixedUser?: { id: number; username: string } | null
  onSuccess?: () => void
}

type CouponGrantFormValues = {
  user_ids: string[]
  amount_dollars: number
  expires_at: Date
  models: string[]
  remark: string
}

function getCouponGrantSchema(t: TFunction, hasFixedUser: boolean) {
  return z.object({
    user_ids: hasFixedUser
      ? z.array(z.string())
      : z
          .array(z.string())
          .min(1, t('Please select at least one user'))
          .max(
            COUPON_VALIDATION.MAX_BATCH_USERS,
            t('You can grant to at most {{max}} users at once', {
              max: COUPON_VALIDATION.MAX_BATCH_USERS,
            })
          ),
    amount_dollars: z.number().positive(t('Amount must be a positive number')),
    expires_at: z.date().refine((date) => date.getTime() > Date.now(), {
      message: t('Expiration time must be in the future'),
    }),
    models: z.array(z.string()).max(COUPON_VALIDATION.MAX_MODELS),
    remark: z.string().max(COUPON_VALIDATION.MAX_REMARK_LENGTH),
  })
}

export function CouponGrantDrawer({
  open,
  onOpenChange,
  fixedUser,
  onSuccess,
}: CouponGrantDrawerProps) {
  const { t } = useTranslation()
  const [isSubmitting, setIsSubmitting] = useState(false)

  const form = useForm<CouponGrantFormValues>({
    resolver: zodResolver(getCouponGrantSchema(t, !!fixedUser)),
    defaultValues: {
      user_ids: [],
      amount_dollars: 10,
      models: [],
      remark: '',
    },
  })

  useEffect(() => {
    if (!open) return
    form.reset({
      user_ids: fixedUser ? [String(fixedUser.id)] : [],
      amount_dollars: 10,
      expires_at: new Date(Date.now() + 30 * 86400_000),
      models: [],
      remark: '',
    })
  }, [open, fixedUser, form])

  // Remote user search: the first page alone would never surface older
  // accounts, so typing a keyword queries the server (same as billing filter).
  const [userQuery, setUserQuery] = useState('')
  const debouncedUserQuery = useDebounce(userQuery, 300).trim()

  const { data: userOptions = [] } = useQuery({
    queryKey: ['coupon-grant-user-options'],
    queryFn: async () => {
      const result = await getUsers({ p: 1, page_size: 100 })
      return (result.data?.items ?? []).map((user) => ({
        label: `${user.username} (#${user.id})`,
        value: String(user.id),
      }))
    },
    staleTime: 5 * 60 * 1000,
    enabled: open && !fixedUser,
  })

  const { data: searchedUserOptions = [] } = useQuery({
    queryKey: ['coupon-grant-user-search', debouncedUserQuery],
    queryFn: async () => {
      const result = await searchUsers({
        keyword: debouncedUserQuery,
        p: 1,
        page_size: 100,
      })
      return (result.data?.items ?? []).map((user) => ({
        label: `${user.username} (#${user.id})`,
        value: String(user.id),
      }))
    },
    staleTime: 5 * 60 * 1000,
    enabled: open && !fixedUser && debouncedUserQuery !== '',
  })

  // Keep labels for already-picked users after search results change.
  const userLabelCache = useRef(new Map<string, Option>())
  useEffect(() => {
    for (const option of [...userOptions, ...searchedUserOptions]) {
      userLabelCache.current.set(option.value, option)
    }
  }, [userOptions, searchedUserOptions])

  const selectedUserIds = form.watch('user_ids')
  const mergedUserOptions = useMemo(() => {
    const source = debouncedUserQuery ? searchedUserOptions : userOptions
    const merged = new Map(source.map((option) => [option.value, option]))
    for (const value of selectedUserIds) {
      const cached = userLabelCache.current.get(value)
      if (cached && !merged.has(value)) merged.set(value, cached)
    }
    return [...merged.values()]
  }, [debouncedUserQuery, searchedUserOptions, userOptions, selectedUserIds])

  // Model candidates come from the pricing catalog; custom names are allowed
  // because coupon matching is exact and some models may not be listed yet.
  const pricing = useQuery({
    queryKey: ['pricing'],
    queryFn: getPricing,
    staleTime: 5 * 60 * 1000,
    enabled: open,
  })
  const modelOptions = useMemo(
    () =>
      (pricing.data?.data ?? [])
        .map((model) => model.model_name)
        .filter(Boolean)
        .sort((a, b) => a.localeCompare(b))
        .map((name) => ({ value: name, label: name })),
    [pricing.data]
  )

  const onSubmit = async (data: CouponGrantFormValues) => {
    setIsSubmitting(true)
    try {
      const result = await createCoupons({
        user_ids: fixedUser
          ? [fixedUser.id]
          : data.user_ids.map((id) => Number(id)),
        amount: parseQuotaFromDollars(data.amount_dollars),
        models: data.models,
        expires_at: Math.floor(data.expires_at.getTime() / 1000),
        remark: data.remark.trim(),
      })
      if (!result.success) {
        toast.error(result.message || t('Failed to grant coupons'))
        return
      }
      const created = result.data?.created?.length ?? 0
      const failed = result.data?.failed ?? []
      toast.success(t('Granted {{count}} coupons', { count: created }))
      if (failed.length > 0) {
        toast.error(
          t('{{count}} users failed: {{detail}}', {
            count: failed.length,
            detail: failed
              .map((item) => `#${item.user_id} ${item.error}`)
              .join('; '),
          })
        )
      }
      onOpenChange(false)
      onSuccess?.()
    } finally {
      setIsSubmitting(false)
    }
  }

  const { meta: currencyMeta } = getCurrencyDisplay()
  const currencyLabel = getCurrencyLabel()
  const tokensOnly = currencyMeta.kind === 'tokens'
  const amountLabel = t('Amount ({{currency}})', { currency: currencyLabel })

  return (
    <Sheet
      open={open}
      onOpenChange={(v) => {
        onOpenChange(v)
        if (!v) form.reset()
      }}
    >
      <SheetContent className={sideDrawerContentClassName('sm:max-w-[600px]')}>
        <SheetHeader className={sideDrawerHeaderClassName()}>
          <SheetTitle>{t('Grant Coupons')}</SheetTitle>
          <SheetDescription>
            {fixedUser
              ? t('Grant a coupon to {{name}}.', {
                  name: fixedUser.username,
                })
              : t(
                  'Grant coupons to selected users. A coupon is used only when its remaining balance covers the full request cost.'
                )}
          </SheetDescription>
        </SheetHeader>
        <Form {...form}>
          <form
            id='coupon-grant-form'
            onSubmit={form.handleSubmit(onSubmit)}
            className={sideDrawerFormClassName()}
          >
            <SideDrawerSection>
              {!fixedUser && (
                <FormField
                  control={form.control}
                  name='user_ids'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Users')}</FormLabel>
                      <FormControl>
                        <MultiSelect
                          options={mergedUserOptions}
                          selected={field.value}
                          onChange={field.onChange}
                          placeholder={t('Select users')}
                          maxVisibleChips={4}
                          remoteSearch
                          onSearchChange={setUserQuery}
                        />
                      </FormControl>
                      <FormDescription>
                        {t('Search by username, display name or email.')}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              )}

              <FormField
                control={form.control}
                name='amount_dollars'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{amountLabel}</FormLabel>
                    <FormControl>
                      <Input
                        {...field}
                        type='number'
                        step={tokensOnly ? 1 : 0.01}
                        placeholder={t('Enter the coupon face value')}
                        onChange={(e) =>
                          field.onChange(Number.parseFloat(e.target.value) || 0)
                        }
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Each selected user receives one coupon of this amount.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='expires_at'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Expiration Time')}</FormLabel>
                    <div className='flex flex-col gap-2'>
                      <FormControl>
                        <DateTimePicker
                          value={field.value}
                          onChange={field.onChange}
                          placeholder={t('Select expiration time')}
                        />
                      </FormControl>
                      <div className='grid grid-cols-4 gap-1.5 sm:flex sm:gap-2'>
                        <Button
                          type='button'
                          variant='outline'
                          size='sm'
                          onClick={() =>
                            form.setValue(
                              'expires_at',
                              new Date(Date.now() + 7 * 86400_000),
                              { shouldValidate: true }
                            )
                          }
                        >
                          {t('1W')}
                        </Button>
                        <Button
                          type='button'
                          variant='outline'
                          size='sm'
                          onClick={() =>
                            form.setValue(
                              'expires_at',
                              new Date(Date.now() + 30 * 86400_000),
                              { shouldValidate: true }
                            )
                          }
                        >
                          {t('1M')}
                        </Button>
                        <Button
                          type='button'
                          variant='outline'
                          size='sm'
                          onClick={() =>
                            form.setValue(
                              'expires_at',
                              new Date(Date.now() + 90 * 86400_000),
                              { shouldValidate: true }
                            )
                          }
                        >
                          {t('3M')}
                        </Button>
                        <Button
                          type='button'
                          variant='outline'
                          size='sm'
                          onClick={() =>
                            form.setValue(
                              'expires_at',
                              new Date(Date.now() + 365 * 86400_000),
                              { shouldValidate: true }
                            )
                          }
                        >
                          {t('1Y')}
                        </Button>
                      </div>
                    </div>
                    <FormDescription>
                      {t('Expired coupons can no longer be used.')}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='models'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Applicable Models')}</FormLabel>
                    <FormControl>
                      <MultiSelect
                        options={modelOptions}
                        selected={field.value}
                        onChange={field.onChange}
                        placeholder={t('All models')}
                        allowCreate
                        maxVisibleChips={6}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Leave empty to apply to all models. Names must match the request model exactly.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='remark'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Remark')}</FormLabel>
                    <FormControl>
                      <Textarea
                        {...field}
                        rows={2}
                        placeholder={t('Optional remark shown to the user')}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </SideDrawerSection>
          </form>
        </Form>
        <SheetFooter className={sideDrawerFooterClassName()}>
          <SheetClose render={<Button variant='outline' />}>
            {t('Close')}
          </SheetClose>
          <Button
            form='coupon-grant-form'
            type='submit'
            disabled={isSubmitting}
          >
            {isSubmitting ? t('Saving...') : t('Grant')}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  )
}
