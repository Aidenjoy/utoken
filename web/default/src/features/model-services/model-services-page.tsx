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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  CircleAlert,
  CircleCheck,
  Loader2,
  Pencil,
  Plus,
  RefreshCw,
  ServerCog,
  Trash2,
} from 'lucide-react'
import * as React from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout'
import { PasswordInput } from '@/components/password-input'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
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
import { Skeleton } from '@/components/ui/skeleton'

import {
  checkServiceUsage,
  createModelService,
  deleteModelService,
  forceDeleteModelService,
  listModelServices,
  testModelService,
  updateModelService,
  type ExternalModel,
  type ModelService,
  type ModelServiceInput,
  type ServiceUsage,
} from './api'

type FormState = {
  id?: number
  name: string
  baseUrl: string
  apiKey: string
  /** 编辑时记录的已保存地址，用于判断地址是否被修改 */
  savedBaseUrl: string
}

const EMPTY_FORM: FormState = {
  name: '',
  baseUrl: '',
  apiKey: '',
  savedBaseUrl: '',
}

function toFormState(service: ModelService): FormState {
  return {
    id: service.id,
    name: service.name,
    baseUrl: service.baseUrl,
    apiKey: '',
    savedBaseUrl: service.baseUrl,
  }
}

/**
 * 只提交名称、Base URL 与 API Key。
 * 四种默认模型字段继续保留在数据库中用于历史数据兼容，但不再由本页维护，
 * 避免与视频工厂的能力绑定形成两套互相冲突的默认模型配置。
 */
function toInput(form: FormState): ModelServiceInput {
  return {
    name: form.name.trim(),
    baseUrl: form.baseUrl.trim(),
    apiKey: form.apiKey.trim() || undefined,
  }
}

/** 从后端业务响应或 axios 错误中取出可展示的错误信息 */
function errorMessage(error: unknown, fallback: string): string {
  const err = error as {
    response?: { data?: { message?: string; error?: { message?: string } } }
    message?: string
  }
  return (
    err?.response?.data?.message ||
    err?.response?.data?.error?.message ||
    err?.message ||
    fallback
  )
}

export function ModelServicesPage() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()

  const [dialogOpen, setDialogOpen] = React.useState(false)
  const [form, setForm] = React.useState<FormState>(EMPTY_FORM)
  const [models, setModels] = React.useState<ExternalModel[]>([])
  const [testError, setTestError] = React.useState<string | null>(null)
  const [tested, setTested] = React.useState(false)
  const [deleting, setDeleting] = React.useState<ModelService | null>(null)
  const [usage, setUsage] = React.useState<ServiceUsage | null>(null)
  /** 测试请求序号：丢弃过期的异步结果，避免覆盖当前表单 */
  const testSeq = React.useRef(0)

  const servicesQuery = useQuery({
    queryKey: ['model-services'],
    queryFn: listModelServices,
  })
  const services = servicesQuery.data?.data ?? []

  /** 模型服务变更后，所有依赖模型列表的页面缓存都必须失效 */
  const invalidateModelCaches = () => {
    void queryClient.invalidateQueries({ queryKey: ['model-services'] })
    void queryClient.invalidateQueries({
      queryKey: ['creative-available-models'],
    })
    void queryClient.invalidateQueries({ queryKey: ['director', 'settings'] })
  }

  const resetTestState = () => {
    testSeq.current += 1
    setModels([])
    setTestError(null)
    setTested(false)
  }

  const openCreate = () => {
    setForm(EMPTY_FORM)
    resetTestState()
    setDialogOpen(true)
  }

  const openEdit = (service: ModelService) => {
    setForm(toFormState(service))
    resetTestState()
    setDialogOpen(true)
  }

  const testMutation = useMutation({
    mutationFn: async () => {
      // 始终提交当前待保存的地址；Key 为空时由后端判断地址是否被修改，
      // 地址变了却没给新 Key 时后端会拒绝，避免把旧凭证发送到新地址。
      const seq = ++testSeq.current
      const res = await testModelService({
        serviceId: form.id,
        baseUrl: form.baseUrl.trim(),
        apiKey: form.apiKey.trim(),
      })
      return { res, seq }
    },
    onSuccess: ({ res, seq }) => {
      if (seq !== testSeq.current) return
      if (res.success) {
        setModels(res.data?.models ?? [])
        setTestError(null)
        setTested(true)
        if ((res.data?.models ?? []).length === 0) {
          toast.warning(
            t('Connected, but this API Key has no accessible models.')
          )
        } else {
          toast.success(t('Connection successful'))
        }
      } else {
        setModels([])
        setTestError(res.message || t('Connection failed'))
        setTested(false)
      }
    },
    onError: (error) => {
      setModels([])
      setTested(false)
      setTestError(errorMessage(error, t('Connection failed')))
    },
  })

  const saveMutation = useMutation({
    mutationFn: async () => {
      const input = toInput(form)
      if (form.id) return updateModelService(form.id, input)
      return createModelService(input)
    },
    onSuccess: (res) => {
      if (res.success) {
        toast.success(t('Settings saved'))
        invalidateModelCaches()
        setDialogOpen(false)
      } else {
        toast.error(res.message || t('Failed to save'))
      }
    },
    onError: (error) => {
      toast.error(errorMessage(error, t('Failed to save')))
    },
  })

  const usageQuery = useMutation({
    mutationFn: (id: number) => checkServiceUsage(id),
    onSuccess: (res) => {
      setUsage(res.success ? (res.data ?? null) : null)
    },
    onError: () => setUsage(null),
  })

  const deleteMutation = useMutation({
    mutationFn: ({ id, force }: { id: number; force: boolean }) =>
      force ? forceDeleteModelService(id) : deleteModelService(id),
    onSuccess: (res) => {
      if (res.success) {
        toast.success(t('Deleted'))
        invalidateModelCaches()
        setDeleting(null)
        setUsage(null)
      } else {
        toast.error(res.message || t('Failed to delete'))
      }
    },
    onError: (error) => {
      toast.error(errorMessage(error, t('Failed to delete')))
    },
  })

  const openDelete = (service: ModelService) => {
    setDeleting(service)
    setUsage(null)
    usageQuery.mutate(service.id)
  }

  const canTest = form.baseUrl.trim() !== ''
  const canSave =
    form.name.trim() !== '' &&
    form.baseUrl.trim() !== '' &&
    (Boolean(form.id) || form.apiKey.trim() !== '')

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Model Services')}</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='mx-auto max-w-3xl space-y-6'>
          <Alert>
            <ServerCog aria-hidden='true' className='size-4' />
            <AlertDescription>
              {t(
                'Connect your own model services. Models are called directly with your Base URL and API Key; billing is handled entirely by the service you connect.'
              )}
            </AlertDescription>
          </Alert>

          <div className='flex justify-end'>
            <Button onClick={openCreate}>
              <Plus className='size-4' />
              {t('Add model service')}
            </Button>
          </div>

          {servicesQuery.isPending && (
            <div className='space-y-3'>
              <Skeleton className='h-28 w-full' />
              <Skeleton className='h-28 w-full' />
            </div>
          )}

          {!servicesQuery.isPending && services.length === 0 && (
            <Card>
              <CardContent className='text-muted-foreground py-10 text-center text-sm'>
                {t('No model service yet. Add one to start creating.')}
              </CardContent>
            </Card>
          )}

          {!servicesQuery.isPending && services.length > 0 && (
            <div className='space-y-3'>
              {services.map((service) => (
                <Card key={service.id}>
                  <CardHeader className='flex flex-row items-start justify-between gap-3'>
                    <div className='min-w-0 space-y-1'>
                      <CardTitle className='truncate'>{service.name}</CardTitle>
                      <CardDescription className='truncate'>
                        {service.baseUrl}
                      </CardDescription>
                    </div>
                    <div className='flex shrink-0 items-center gap-1'>
                      <Button
                        variant='ghost'
                        size='icon'
                        aria-label={t('Edit')}
                        onClick={() => openEdit(service)}
                      >
                        <Pencil className='size-4' />
                      </Button>
                      <Button
                        variant='ghost'
                        size='icon'
                        aria-label={t('Delete')}
                        onClick={() => openDelete(service)}
                      >
                        <Trash2 className='size-4' />
                      </Button>
                    </div>
                  </CardHeader>
                  <CardContent className='space-y-2'>
                    <p className='text-muted-foreground text-xs'>
                      {t('API Key')}: {service.apiKeyHint || '****'} ·{' '}
                      {t('Credential version')}: {service.version}
                    </p>
                  </CardContent>
                </Card>
              ))}
            </div>
          )}
        </div>

        <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
          <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-xl'>
            <DialogHeader>
              <DialogTitle>
                {form.id ? t('Edit model service') : t('Add model service')}
              </DialogTitle>
              <DialogDescription>
                {t(
                  'The API Key is encrypted on the server and never returned to the browser.'
                )}
              </DialogDescription>
            </DialogHeader>

            <div className='space-y-4'>
              <div className='grid gap-2'>
                <Label htmlFor='ms-name'>{t('Name')}</Label>
                <Input
                  id='ms-name'
                  value={form.name}
                  maxLength={128}
                  placeholder={t('My model service')}
                  onChange={(event) =>
                    setForm((prev) => ({ ...prev, name: event.target.value }))
                  }
                />
              </div>

              <div className='grid gap-2'>
                <Label htmlFor='ms-base-url'>{t('Base URL')}</Label>
                <Input
                  id='ms-base-url'
                  value={form.baseUrl}
                  placeholder='https://api.example.com'
                  onChange={(event) => {
                    resetTestState()
                    setForm((prev) => ({
                      ...prev,
                      baseUrl: event.target.value,
                    }))
                  }}
                />
              </div>

              <div className='grid gap-2'>
                <Label htmlFor='ms-api-key'>{t('API Key')}</Label>
                <PasswordInput
                  id='ms-api-key'
                  value={form.apiKey}
                  autoComplete='off'
                  placeholder={
                    form.id
                      ? t('Leave empty to keep the saved key')
                      : t('Enter your API Key')
                  }
                  onChange={(event) => {
                    resetTestState()
                    setForm((prev) => ({
                      ...prev,
                      apiKey: event.target.value,
                    }))
                  }}
                />
              </div>

              <div className='flex items-center gap-3'>
                <Button
                  type='button'
                  variant='outline'
                  disabled={!canTest || testMutation.isPending}
                  onClick={() => testMutation.mutate()}
                >
                  {testMutation.isPending ? (
                    <Loader2 className='size-4 animate-spin' />
                  ) : (
                    <RefreshCw className='size-4' />
                  )}
                  {t('Test connection')}
                </Button>
                {tested && !testError && (
                  <span className='text-muted-foreground flex items-center gap-1 text-xs'>
                    <CircleCheck className='size-4' />
                    {t('{{count}} models available', { count: models.length })}
                  </span>
                )}
              </div>

              {testError && (
                <Alert variant='destructive'>
                  <CircleAlert aria-hidden='true' className='size-4' />
                  <AlertDescription className='break-words'>
                    {testError}
                  </AlertDescription>
                </Alert>
              )}

              <p className='text-muted-foreground border-t pt-4 text-xs'>
                {t(
                  'Models are discovered automatically from this API Key and sorted by capability. Each business page picks the model it needs.'
                )}
              </p>
            </div>

            <DialogFooter>
              <Button variant='outline' onClick={() => setDialogOpen(false)}>
                {t('Cancel')}
              </Button>
              <Button
                disabled={!canSave || saveMutation.isPending}
                onClick={() => saveMutation.mutate()}
              >
                {saveMutation.isPending && (
                  <Loader2 className='size-4 animate-spin' />
                )}
                {t('Save')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        <Dialog
          open={Boolean(deleting)}
          onOpenChange={(open) => {
            if (!open) setDeleting(null)
          }}
        >
          <DialogContent className='sm:max-w-md'>
            <DialogHeader>
              <DialogTitle>{t('Delete model service')}</DialogTitle>
              <DialogDescription>
                {t(
                  'Deleting this service revokes every stored credential. Historical tasks using it can no longer be queried.'
                )}
              </DialogDescription>
            </DialogHeader>
            {usage &&
              (usage.boundCapabilities.length > 0 ||
                usage.pendingTasks > 0) && (
                <Alert variant='destructive'>
                  <CircleAlert aria-hidden='true' className='size-4' />
                  <AlertDescription className='text-xs break-words'>
                    {usage.boundCapabilities.length > 0 && (
                      <div>
                        {t('Still bound to')}:{' '}
                        {usage.boundCapabilities.join('、')}
                      </div>
                    )}
                    {usage.pendingTasks > 0 && (
                      <div>
                        {t(
                          '{{count}} unfinished video tasks will lose upstream access',
                          {
                            count: usage.pendingTasks,
                          }
                        )}
                      </div>
                    )}
                  </AlertDescription>
                </Alert>
              )}
            <DialogFooter>
              <Button variant='outline' onClick={() => setDeleting(null)}>
                {t('Cancel')}
              </Button>
              <Button
                variant='destructive'
                disabled={deleteMutation.isPending || usageQuery.isPending}
                onClick={() =>
                  deleting &&
                  deleteMutation.mutate({
                    id: deleting.id,
                    force:
                      (usage?.boundCapabilities.length ?? 0) > 0 ||
                      (usage?.pendingTasks ?? 0) > 0,
                  })
                }
              >
                {deleteMutation.isPending && (
                  <Loader2 className='size-4 animate-spin' />
                )}
                {t('Delete')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
