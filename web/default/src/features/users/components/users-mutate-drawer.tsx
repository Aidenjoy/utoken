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
import { Pencil } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  SideDrawerSection,
  sideDrawerContentClassName,
  sideDrawerFooterClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
} from '@/components/drawer-layout'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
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
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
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
import {
  ADMIN_MENU_ACTIONS,
  ADMIN_PERMISSION_RESOURCES,
  ADMIN_SETTINGS_ACTIONS,
  EMPTY_PERMISSION_CATALOG,
  normalizeAdminPermissions,
  type PermissionActionDef,
} from '@/lib/admin-permissions'
import { getCurrencyDisplay, getCurrencyLabel } from '@/lib/currency'
import { formatQuota, parseQuotaFromDollars } from '@/lib/format'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import {
  createUser,
  updateUser,
  getUser,
  getGroups,
  getPermissionCatalog,
} from '../api'
import { BINDING_FIELDS, ERROR_MESSAGES, SUCCESS_MESSAGES } from '../constants'
import {
  userFormSchema,
  type UserFormValues,
  USER_FORM_DEFAULT_VALUES,
  transformFormDataToPayload,
  transformUserToFormDefaults,
} from '../lib'
import type { User } from '../types'
import { UserQuotaDialog } from './user-quota-dialog'
import { useUsers } from './users-provider'

type UsersMutateDrawerProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  currentRow?: User
}

// 权限勾选区与侧边栏同序：运营工作台在上、管理员居中、系统设置在下。
// 移入运营工作台的三个设置页沿用原设置分区权限，故在此以页面名展示。
type PermissionEditorEntry = {
  resource: string
  action: string
  labelKey?: string
  descriptionKey?: string
}

const PERMISSION_EDITOR_GROUPS: {
  titleKey: string
  absorbs?: string
  entries: PermissionEditorEntry[]
}[] = [
  {
    titleKey: 'Operations Workbench',
    entries: [
      {
        resource: ADMIN_PERMISSION_RESOURCES.MENU,
        action: ADMIN_MENU_ACTIONS.OPERATIONS_WORKBENCH,
      },
      {
        resource: ADMIN_PERMISSION_RESOURCES.MENU,
        action: ADMIN_MENU_ACTIONS.USAGE_LOGS,
      },
      {
        resource: ADMIN_PERMISSION_RESOURCES.MENU,
        action: ADMIN_MENU_ACTIONS.TASK_LOGS,
      },
      {
        resource: ADMIN_PERMISSION_RESOURCES.MENU,
        action: ADMIN_MENU_ACTIONS.USER_BILLING,
      },
      {
        resource: ADMIN_PERMISSION_RESOURCES.MENU,
        action: ADMIN_MENU_ACTIONS.CHANNEL_BILLING,
      },
      {
        resource: ADMIN_PERMISSION_RESOURCES.MENU,
        action: ADMIN_MENU_ACTIONS.UPSTREAM_DISCOUNTS,
      },
      {
        resource: ADMIN_PERMISSION_RESOURCES.MENU,
        action: ADMIN_MENU_ACTIONS.DISCOUNT_TEMPLATES,
      },
      {
        resource: ADMIN_PERMISSION_RESOURCES.SETTINGS,
        action: ADMIN_SETTINGS_ACTIONS.BILLING,
        labelKey: 'Site Discount',
        descriptionKey:
          'Open the Site Discount page. Shares the Billing & Payment settings permission.',
      },
      {
        resource: ADMIN_PERMISSION_RESOURCES.SETTINGS,
        action: ADMIN_SETTINGS_ACTIONS.MODELS,
        labelKey: 'Model Info',
        descriptionKey:
          'Open the Model Info page. Shares the Models & Routing settings permission.',
      },
      {
        resource: ADMIN_PERMISSION_RESOURCES.SETTINGS,
        action: ADMIN_SETTINGS_ACTIONS.OPERATIONS,
        labelKey: 'Release files',
        descriptionKey:
          'Open the Release files page. Shares the Operations settings permission.',
      },
    ],
  },
  {
    titleKey: 'Admin',
    absorbs: ADMIN_PERMISSION_RESOURCES.MENU,
    entries: [
      ADMIN_MENU_ACTIONS.CHANNELS,
      ADMIN_MENU_ACTIONS.ASSET_SYNC,
      ADMIN_MENU_ACTIONS.MODELS,
      ADMIN_MENU_ACTIONS.USERS,
      ADMIN_MENU_ACTIONS.ORGANIZATIONS,
      ADMIN_MENU_ACTIONS.TOKEN_RATES,
      ADMIN_MENU_ACTIONS.AGENTS,
      ADMIN_MENU_ACTIONS.COST_CALCULATOR,
      ADMIN_MENU_ACTIONS.REDEMPTION,
      ADMIN_MENU_ACTIONS.SUBSCRIPTIONS,
      ADMIN_MENU_ACTIONS.COUPONS,
      ADMIN_MENU_ACTIONS.SYSTEM_INFO,
    ].map((action) => ({ resource: ADMIN_PERMISSION_RESOURCES.MENU, action })),
  },
  {
    titleKey: 'System Settings',
    absorbs: ADMIN_PERMISSION_RESOURCES.SETTINGS,
    entries: [
      ADMIN_SETTINGS_ACTIONS.SITE,
      ADMIN_SETTINGS_ACTIONS.AUTH,
      ADMIN_SETTINGS_ACTIONS.SECURITY,
      ADMIN_SETTINGS_ACTIONS.CONTENT,
    ].map((action) => ({
      resource: ADMIN_PERMISSION_RESOURCES.SETTINGS,
      action,
    })),
  },
]

export function UsersMutateDrawer({
  open,
  onOpenChange,
  currentRow,
}: UsersMutateDrawerProps) {
  const { t } = useTranslation()
  const isUpdate = !!currentRow
  const { triggerRefresh } = useUsers()
  const currentUser = useAuthStore((s) => s.auth.user)
  // 用户管理员（运营）创建用户时角色固定为普通用户，不展示角色选择，
  // 也无需拉取仅 Admin 可见的分组/权限目录
  const isUserManager = (currentUser?.role ?? 0) < ROLE.ADMIN
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [quotaDialogOpen, setQuotaDialogOpen] = useState(false)

  // Fetch groups
  const { data: groupsData } = useQuery({
    queryKey: ['groups'],
    queryFn: getGroups,
    staleTime: 5 * 60 * 1000,
    enabled: !isUserManager,
  })

  const groups = groupsData?.data || []

  // Permission catalog is owned by the backend; fetched once and reused.
  const { data: permissionCatalog = EMPTY_PERMISSION_CATALOG } = useQuery({
    queryKey: ['admin-permission-catalog'],
    queryFn: getPermissionCatalog,
    staleTime: 5 * 60 * 1000,
    enabled: !isUserManager,
  })

  const form = useForm<UserFormValues>({
    resolver: zodResolver(userFormSchema),
    defaultValues: USER_FORM_DEFAULT_VALUES,
  })

  // Load existing data when updating
  useEffect(() => {
    if (open && isUpdate && currentRow) {
      // For update, fetch fresh data
      getUser(currentRow.id)
        .then((result) => {
          if (result.success && result.data) {
            form.reset(transformUserToFormDefaults(result.data))
          }
        })
        .catch(() => {
          toast.error(t(ERROR_MESSAGES.UNEXPECTED))
        })
    } else if (open && !isUpdate) {
      // For create, reset to defaults
      form.reset(USER_FORM_DEFAULT_VALUES)
    }
  }, [open, isUpdate, currentRow, form, t])

  const { meta: currencyMeta } = getCurrencyDisplay()
  const currencyLabel = getCurrencyLabel()
  const tokensOnly = currencyMeta.kind === 'tokens'

  const currentQuotaRaw = form.watch('quota_dollars') || 0
  const selectedRole = form.watch('role')
  const canEditAdminPermissions = currentUser?.role === ROLE.SUPER_ADMIN
  const targetIsAdmin = (selectedRole ?? currentRow?.role ?? 0) >= ROLE.ADMIN

  const onSubmit = async (data: UserFormValues) => {
    if (!isUpdate) {
      const passwordLength = data.password?.length || 0
      if (passwordLength < 8 || passwordLength > 20) {
        form.setError('password', {
          type: 'manual',
          message: t('Password must be between 8 and 20 characters'),
        })
        return
      }
    }

    setIsSubmitting(true)
    try {
      const payload = transformFormDataToPayload(
        data,
        currentRow?.id,
        permissionCatalog
      )
      const result = isUpdate
        ? await updateUser(payload as typeof payload & { id: number })
        : await createUser(payload)

      if (result.success) {
        toast.success(
          isUpdate
            ? t(SUCCESS_MESSAGES.USER_UPDATED)
            : t(SUCCESS_MESSAGES.USER_CREATED)
        )
        onOpenChange(false)
        triggerRefresh()
      } else {
        toast.error(
          result.message ||
            (isUpdate
              ? t(ERROR_MESSAGES.UPDATE_FAILED)
              : t(ERROR_MESSAGES.CREATE_FAILED))
        )
      }
    } catch {
      toast.error(t(ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setIsSubmitting(false)
    }
  }

  const refreshUserData = async () => {
    if (!currentRow) return
    const result = await getUser(currentRow.id)
    if (result.success && result.data) {
      form.reset(transformUserToFormDefaults(result.data))
    }
    triggerRefresh()
  }

  return (
    <>
      <Sheet
        open={open}
        onOpenChange={(v) => {
          onOpenChange(v)
          if (!v) {
            form.reset()
          }
        }}
      >
        <SheetContent
          className={sideDrawerContentClassName('sm:max-w-[600px]')}
        >
          <SheetHeader className={sideDrawerHeaderClassName()}>
            <SheetTitle>
              {isUpdate ? t('Update') : t('Create')} {t('User')}
            </SheetTitle>
            <SheetDescription>
              {isUpdate
                ? t('Update the user by providing necessary info.')
                : t('Add a new user by providing necessary info.')}
            </SheetDescription>
          </SheetHeader>
          <Form {...form}>
            <form
              id='user-form'
              onSubmit={form.handleSubmit(onSubmit)}
              className={sideDrawerFormClassName()}
            >
              {/* Basic Information */}
              <SideDrawerSection>
                <h3 className='text-sm font-medium'>
                  {t('Basic Information')}
                </h3>

                <FormField
                  control={form.control}
                  name='username'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Username')}</FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          placeholder={t('Enter username')}
                          disabled={isUpdate}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                {!isUserManager && (
                  <FormField
                    control={form.control}
                    name='role'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Role')}</FormLabel>
                        <Select
                          items={[
                            { value: '1', label: t('Common User') },
                            { value: '5', label: t('User Manager') },
                            { value: '10', label: t('Admin') },
                          ]}
                          onValueChange={(value) =>
                            value !== null &&
                            field.onChange(Number.parseInt(value))
                          }
                          value={String(field.value)}
                        >
                          <FormControl>
                            <SelectTrigger>
                              <SelectValue placeholder={t('Select a role')} />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent alignItemWithTrigger={false}>
                            <SelectGroup>
                              <SelectItem value='1'>
                                {t('Common User')}
                              </SelectItem>
                              <SelectItem value='5'>
                                {t('User Manager')}
                              </SelectItem>
                              <SelectItem value='10'>{t('Admin')}</SelectItem>
                            </SelectGroup>
                          </SelectContent>
                        </Select>
                        <FormDescription>
                          {t("Set the user's role (cannot be Root)")}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                )}

                <FormField
                  control={form.control}
                  name='display_name'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Display Name')}</FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          placeholder={t('Enter display name')}
                        />
                      </FormControl>
                      <FormDescription>
                        {t('Leave empty to use username')}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                {isUpdate && (
                  <FormField
                    control={form.control}
                    name='remark'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Remark')}</FormLabel>
                        <FormControl>
                          <Textarea
                            {...field}
                            placeholder={t('Optional remark')}
                            rows={3}
                          />
                        </FormControl>
                        <FormDescription>
                          {t('Admin notes (only visible to admins)')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                )}

                <FormField
                  control={form.control}
                  name='password'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Password')}</FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          type='password'
                          placeholder={
                            isUpdate
                              ? t('Leave empty to keep unchanged')
                              : t('Enter password (8-20 characters)')
                          }
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </SideDrawerSection>

              {/* Group & Quota Settings (Update only) */}
              {isUpdate && (
                <SideDrawerSection>
                  <h3 className='text-sm font-medium'>{t('Group & Quota')}</h3>

                  <FormField
                    control={form.control}
                    name='group'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Group')}</FormLabel>
                        <Select
                          items={groups.map((group) => ({
                            value: group,
                            label: group,
                          }))}
                          onValueChange={field.onChange}
                          value={field.value}
                        >
                          <FormControl>
                            <SelectTrigger>
                              <SelectValue placeholder={t('Select a group')} />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent alignItemWithTrigger={false}>
                            <SelectGroup>
                              {groups.map((group) => (
                                <SelectItem key={group} value={group}>
                                  {group}
                                </SelectItem>
                              ))}
                            </SelectGroup>
                          </SelectContent>
                        </Select>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='quota_dollars'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>
                          {t('Remaining Quota ({{currency}})', {
                            currency: currencyLabel,
                          })}
                        </FormLabel>
                        <div className='flex gap-2'>
                          <FormControl>
                            <Input
                              value={
                                tokensOnly
                                  ? String(field.value || 0)
                                  : (field.value || 0).toFixed(6)
                              }
                              readOnly
                              className='flex-1'
                            />
                          </FormControl>
                          <Button
                            type='button'
                            variant='outline'
                            onClick={() => setQuotaDialogOpen(true)}
                          >
                            <Pencil className='mr-1 h-4 w-4' />
                            {t('Adjust Quota')}
                          </Button>
                        </div>
                        <FormDescription>
                          {formatQuota(parseQuotaFromDollars(field.value || 0))}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </SideDrawerSection>
              )}

              {canEditAdminPermissions &&
                targetIsAdmin &&
                permissionCatalog.resources.length > 0 && (
                  <SideDrawerSection>
                    <h3 className='text-sm font-medium'>
                      {t('Admin Permissions')}
                    </h3>
                    <p className='text-muted-foreground text-xs'>
                      {t(
                        'Menu permissions control page access and all related API operations. Unchecked menus and their data are unavailable to this administrator.'
                      )}
                    </p>
                    <FormField
                      control={form.control}
                      name='admin_permissions'
                      render={({ field }) => {
                        const selected = normalizeAdminPermissions(
                          field.value,
                          permissionCatalog
                        )
                        const defs = new Map(
                          permissionCatalog.resources.flatMap((resource) =>
                            resource.actions.map((action) => [
                              `${resource.resource}:${action.action}`,
                              action,
                            ])
                          )
                        )
                        const covered = new Set(
                          PERMISSION_EDITOR_GROUPS.flatMap((group) =>
                            group.entries.map(
                              (entry) => `${entry.resource}:${entry.action}`
                            )
                          )
                        )
                        // 后端目录新增的 action 归入对应资源分组，保持可勾选。
                        const extras: Record<string, PermissionActionDef[]> = {}
                        for (const resource of permissionCatalog.resources) {
                          extras[resource.resource] = resource.actions.filter(
                            (action) =>
                              !covered.has(
                                `${resource.resource}:${action.action}`
                              )
                          )
                        }
                        return (
                          <FormItem>
                            <div className='space-y-4 rounded-md border p-3'>
                              {PERMISSION_EDITOR_GROUPS.map((group) => {
                                const entries = [
                                  ...group.entries,
                                  ...(group.absorbs
                                    ? (extras[group.absorbs] ?? []).map(
                                        (action): PermissionEditorEntry => ({
                                          resource: group.absorbs as string,
                                          action: action.action,
                                        })
                                      )
                                    : []),
                                ].filter((entry) =>
                                  defs.has(`${entry.resource}:${entry.action}`)
                                )
                                if (entries.length === 0) return null
                                return (
                                  <div
                                    key={group.titleKey}
                                    className='space-y-2'
                                  >
                                    <div className='text-muted-foreground text-xs font-medium'>
                                      {t(group.titleKey)}
                                    </div>
                                    <div className='space-y-2'>
                                      {entries.map((entry) => {
                                        const def = defs.get(
                                          `${entry.resource}:${entry.action}`
                                        )
                                        return (
                                          <label
                                            key={`${entry.resource}:${entry.action}`}
                                            className='flex items-start gap-3'
                                          >
                                            <Checkbox
                                              checked={
                                                selected[entry.resource]?.[
                                                  entry.action
                                                ] === true
                                              }
                                              onCheckedChange={(checked) => {
                                                field.onChange({
                                                  ...selected,
                                                  [entry.resource]: {
                                                    ...selected[entry.resource],
                                                    [entry.action]:
                                                      checked === true,
                                                  },
                                                })
                                              }}
                                            />
                                            <span className='flex flex-col gap-1'>
                                              <span className='text-sm font-medium'>
                                                {t(
                                                  entry.labelKey ??
                                                    def?.label_key ??
                                                    entry.action
                                                )}
                                              </span>
                                              <span className='text-muted-foreground text-xs'>
                                                {t(
                                                  entry.descriptionKey ??
                                                    def?.description_key ??
                                                    ''
                                                )}
                                              </span>
                                            </span>
                                          </label>
                                        )
                                      })}
                                    </div>
                                  </div>
                                )
                              })}
                            </div>
                            <FormMessage />
                          </FormItem>
                        )
                      }}
                    />
                  </SideDrawerSection>
                )}

              {/* Binding Information (Read-only) */}
              {isUpdate && (
                <SideDrawerSection>
                  <h3 className='text-sm font-medium'>
                    {t('Binding Information')}
                  </h3>
                  <p className='text-muted-foreground text-xs'>
                    {t(
                      'Third-party account bindings (read-only, managed by user in profile settings)'
                    )}
                  </p>

                  <div className='flex flex-col gap-3'>
                    {BINDING_FIELDS.map(({ key, label }) => (
                      <div key={key}>
                        <Label className='text-muted-foreground text-xs'>
                          {t(label)}
                        </Label>
                        <Input
                          value={
                            (currentRow?.[key as keyof User] as string) || '-'
                          }
                          disabled
                          className='mt-1'
                        />
                      </div>
                    ))}
                  </div>
                </SideDrawerSection>
              )}
            </form>
          </Form>
          <SheetFooter className={sideDrawerFooterClassName()}>
            <SheetClose render={<Button variant='outline' />}>
              {t('Close')}
            </SheetClose>
            <Button form='user-form' type='submit' disabled={isSubmitting}>
              {isSubmitting ? t('Saving...') : t('Save changes')}
            </Button>
          </SheetFooter>
        </SheetContent>
      </Sheet>

      {/* Adjust Quota Dialog */}
      {currentRow && (
        <UserQuotaDialog
          open={quotaDialogOpen}
          onOpenChange={setQuotaDialogOpen}
          userId={currentRow.id}
          currentQuota={parseQuotaFromDollars(currentQuotaRaw || 0)}
          onSuccess={refreshUserData}
        />
      )}
    </>
  )
}
