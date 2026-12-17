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
import { useEffect, useRef, useState } from 'react'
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
import { PasswordInput } from '@/components/password-input'
import { PasswordStrength } from '@/components/password-strength'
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
  ADMIN_PERMISSION_ACTIONS,
  ADMIN_PERMISSION_RESOURCES,
  ADMIN_SETTINGS_ACTIONS,
  EMPTY_PERMISSION_CATALOG,
  hasPermission,
  normalizeAdminPermissions,
  type AdminPermissionMatrix,
  type PermissionActionDef,
} from '@/lib/admin-permissions'
import { getCurrencyDisplay, getCurrencyLabel } from '@/lib/currency'
import { formatQuota, parseQuotaFromDollars } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { accountPasswordSchema } from '@/lib/password-policy'
import { ROLE } from '@/lib/roles'
import { AuthOperationError } from '@/lib/secure-verification'
import { requireServerSuccess } from '@/lib/server-error-message'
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
// 网站折扣/模型信息/文件管理已有独立菜单权限（默认未授权），与沿用的系统设置
// 分区权限「任一命中」即可访问；系统设置组勾选点保留，继续控制对应设置分区。
type PermissionEditorEntry = {
  resource: string
  action: string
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
        action: ADMIN_MENU_ACTIONS.OPERATIONS_USERS,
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
        action: ADMIN_MENU_ACTIONS.SUBSCRIPTION_BILLING,
      },
      {
        resource: ADMIN_PERMISSION_RESOURCES.MENU,
        action: ADMIN_MENU_ACTIONS.DISCOUNT_TEMPLATES,
      },
      {
        resource: ADMIN_PERMISSION_RESOURCES.MENU,
        action: ADMIN_MENU_ACTIONS.SITE_DISCOUNT,
      },
      {
        resource: ADMIN_PERMISSION_RESOURCES.MENU,
        action: ADMIN_MENU_ACTIONS.UPSTREAM_DISCOUNTS,
      },
      {
        resource: ADMIN_PERMISSION_RESOURCES.MENU,
        action: ADMIN_MENU_ACTIONS.MODEL_INFO,
      },
      {
        resource: ADMIN_PERMISSION_RESOURCES.MENU,
        action: ADMIN_MENU_ACTIONS.RELEASE_FILES,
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
      ADMIN_MENU_ACTIONS.COLD_STORAGE,
      ADMIN_MENU_ACTIONS.SYSTEM_INFO,
    ].map((action) => ({ resource: ADMIN_PERMISSION_RESOURCES.MENU, action })),
  },
  {
    titleKey: 'System Settings',
    absorbs: ADMIN_PERMISSION_RESOURCES.SETTINGS,
    entries: [
      ADMIN_SETTINGS_ACTIONS.SITE,
      ADMIN_SETTINGS_ACTIONS.AUTH,
      ADMIN_SETTINGS_ACTIONS.BILLING,
      ADMIN_SETTINGS_ACTIONS.MODELS,
      ADMIN_SETTINGS_ACTIONS.SECURITY,
      ADMIN_SETTINGS_ACTIONS.CONTENT,
      ADMIN_SETTINGS_ACTIONS.OPERATIONS,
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
  const { triggerRefresh, requestVerification } = useUsers()
  const currentUser = useAuthStore((s) => s.auth.user)
  // 用户管理员（运营）创建用户时角色固定为普通用户，不展示角色选择，
  // 也无需拉取仅 Admin 可见的分组/权限目录
  const isUserManager = (currentUser?.role ?? 0) < ROLE.ADMIN
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [quotaDialogOpen, setQuotaDialogOpen] = useState(false)
  // Matrix as loaded from the server; an unchanged matrix is not resubmitted so
  // routine edits of an administrator do not require step-up verification.
  const loadedPermissions = useRef<AdminPermissionMatrix | undefined>(undefined)

  // Fetch groups
  const { data: groupsData } = useQuery({
    queryKey: ['groups'],
    queryFn: async () => requireServerSuccess(await getGroups()),
    staleTime: 5 * 60 * 1000,
    enabled: !isUserManager,
  })

  const groups = groupsData?.data || []

  // Permission catalog is owned by the backend; fetched once and reused.
  const { data: permissionCatalog = EMPTY_PERMISSION_CATALOG } = useQuery({
    queryKey: ['admin-permission-catalog'],
    queryFn: async () => requireServerSuccess(await getPermissionCatalog()),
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
            loadedPermissions.current = result.data.admin_permissions
            form.reset(transformUserToFormDefaults(result.data))
          } else {
            handleServerError(result, t('Failed to load'))
          }
        })
        .catch((error) => handleServerError(error, t('Failed to load')))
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
    if (!isUpdate || data.password) {
      if (!accountPasswordSchema.safeParse(data.password ?? '').success) {
        form.setError('password', {
          type: 'manual',
          message: t('Password must contain between 8 and 128 characters.'),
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
      if (
        isUpdate &&
        payload.admin_permissions &&
        JSON.stringify(payload.admin_permissions) ===
          JSON.stringify(
            normalizeAdminPermissions(
              loadedPermissions.current,
              permissionCatalog
            )
          )
      ) {
        delete payload.admin_permissions
      }
      // Resetting a password, rewriting admin permissions, or creating an
      // administrator changes who can sign in or what they may do.
      let proofToken: string | undefined
      if (isUpdate && currentRow) {
        if (payload.password || payload.admin_permissions) {
          const proof = await requestVerification({
            scope: 'admin.user.update',
            context: { user_id: currentRow.id },
            title: t('Verify to update user credentials'),
            description: t(
              'Confirm your identity before changing the account {{username}}.',
              { username: currentRow.username }
            ),
          })
          if (!proof) return
          proofToken = proof.proof_token
        }
      } else if ((payload.role ?? 0) >= ROLE.ADMIN) {
        const proof = await requestVerification({
          scope: 'admin.user.create',
          context: { role: payload.role ?? ROLE.ADMIN },
          title: t('Verify to create administrator'),
          description: t(
            'Confirm your identity before creating an administrator account.'
          ),
        })
        if (!proof) return
        proofToken = proof.proof_token
      }
      const result = isUpdate
        ? await updateUser(
            payload as typeof payload & { id: number },
            proofToken
          )
        : await createUser(payload, proofToken)

      if (result.success) {
        toast.success(
          isUpdate
            ? t(SUCCESS_MESSAGES.USER_UPDATED)
            : t(SUCCESS_MESSAGES.USER_CREATED)
        )
        onOpenChange(false)
        triggerRefresh()
      } else {
        handleServerError(result, t(ERROR_MESSAGES.CREATE_FAILED))
      }
    } catch (error) {
      handleServerError(
        AuthOperationError.from(error),
        t(ERROR_MESSAGES.UNEXPECTED)
      )
    } finally {
      setIsSubmitting(false)
    }
  }

  const refreshUserData = async () => {
    if (!currentRow) return
    try {
      const result = requireServerSuccess(await getUser(currentRow.id))
      if (result.success && result.data) {
        loadedPermissions.current = result.data.admin_permissions
        form.reset(transformUserToFormDefaults(result.data))
      }
      triggerRefresh()
    } catch (error) {
      handleServerError(error, t('Failed to load'))
    }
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
                      <FormControl
                        describedBy={
                          !isUpdate || field.value
                            ? 'user-password-strength'
                            : undefined
                        }
                      >
                        <PasswordInput
                          {...field}
                          value={field.value ?? ''}
                          autoComplete='new-password'
                          placeholder={
                            isUpdate
                              ? t('Leave empty to keep unchanged')
                              : t('Enter password (8–128 characters)')
                          }
                        />
                      </FormControl>
                      <PasswordStrength
                        id='user-password-strength'
                        value={field.value ?? ''}
                        quietWhenEmpty={isUpdate}
                      />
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
                                  : (field.value || 0).toFixed(8)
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
                        const absorbed = new Set(
                          PERMISSION_EDITOR_GROUPS.map(
                            (group) => group.absorbs
                          ).filter(Boolean) as string[]
                        )
                        const sections: {
                          titleKey: string
                          entries: PermissionEditorEntry[]
                        }[] = []
                        for (const group of PERMISSION_EDITOR_GROUPS) {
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
                          if (entries.length > 0) {
                            sections.push({
                              titleKey: group.titleKey,
                              entries,
                            })
                          }
                        }
                        // 目录里未被任何分组认领（entries / absorbs）的资源权限
                        // 仍需展示与勾选，否则后端新增权限在界面上完全不可见；
                        // 这类分组以目录资源自身的标题追加在末尾。
                        for (const resource of permissionCatalog.resources) {
                          if (absorbed.has(resource.resource)) continue
                          const entries = (extras[resource.resource] ?? []).map(
                            (action): PermissionEditorEntry => ({
                              resource: resource.resource,
                              action: action.action,
                            })
                          )
                          if (entries.length > 0) {
                            sections.push({
                              titleKey: resource.label_key,
                              entries,
                            })
                          }
                        }
                        return (
                          <FormItem>
                            <div className='space-y-4 rounded-md border p-3'>
                              {sections.map((group, groupIndex) => {
                                return (
                                  <div
                                    key={`${group.titleKey}-${groupIndex}`}
                                    className='space-y-2'
                                  >
                                    <div className='text-muted-foreground text-xs font-medium'>
                                      {t(group.titleKey)}
                                    </div>
                                    <div className='space-y-2'>
                                      {group.entries.map((entry) => {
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
                                                  def?.label_key ?? entry.action
                                                )}
                                              </span>
                                              <span className='text-muted-foreground text-xs'>
                                                {t(def?.description_key ?? '')}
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
                    {currentUser && (
                      <p className='text-muted-foreground text-xs'>
                        {hasPermission(
                          currentUser,
                          ADMIN_PERMISSION_RESOURCES.CHANNEL,
                          ADMIN_PERMISSION_ACTIONS.SENSITIVE_WRITE
                        )
                          ? t(
                              'Your account can edit sensitive channel settings.'
                            )
                          : t(
                              'Your account cannot edit sensitive channel settings.'
                            )}
                      </p>
                    )}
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
                      'Third-party account bindings (read-only, managed by user in Security & Access)'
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
