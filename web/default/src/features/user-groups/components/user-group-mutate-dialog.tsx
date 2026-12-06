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
import { useEffect } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'

import { createUserGroup, updateUserGroup } from '../api'
import type { UserGroup } from '../types'
import { UserPicker } from './user-picker'

type UserGroupMutateDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  group: UserGroup | null
  onSuccess: () => void
}

export function UserGroupMutateDialog(props: UserGroupMutateDialogProps) {
  const { t } = useTranslation()
  const isUpdate = props.group != null

  const schema = z.object({
    name: z
      .string()
      .trim()
      .min(1, t('Group name is required'))
      .max(64, t('Group name is too long')),
    remark: z.string().trim().max(255, t('Remark is too long')),
    userIds: z.array(z.string()),
  })
  type FormValues = z.infer<typeof schema>

  const form = useForm<FormValues>({
    resolver: zodResolver(schema),
    defaultValues: { name: '', remark: '', userIds: [] },
  })

  useEffect(() => {
    if (!props.open) return
    form.reset({
      name: props.group?.name ?? '',
      remark: props.group?.remark ?? '',
      userIds: [],
    })
  }, [props.open, props.group?.id, props.group?.name, props.group?.remark, form])

  const onSubmit = async (values: FormValues) => {
    try {
      if (isUpdate && props.group) {
        const res = await updateUserGroup(props.group.id, {
          name: values.name,
          remark: values.remark,
        })
        if (res.success) {
          toast.success(t('Updated successfully'))
          props.onSuccess()
          props.onOpenChange(false)
        } else {
          toast.error(res.message || t('Operation failed'))
        }
        return
      }
      const res = await createUserGroup({
        name: values.name,
        remark: values.remark,
        user_ids: values.userIds.map(Number),
      })
      if (res.success) {
        toast.success(t('Created successfully'))
        props.onSuccess()
        props.onOpenChange(false)
      } else {
        toast.error(res.message || t('Operation failed'))
      }
    } catch (e: unknown) {
      toast.error(e instanceof Error ? e.message : t('Operation failed'))
    }
  }

  const submitLabel = isUpdate ? t('Save changes') : t('Create')

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent className='sm:max-w-lg'>
        <DialogHeader className='text-start'>
          <DialogTitle>
            {isUpdate ? t('Edit Group') : t('Create Group')}
          </DialogTitle>
          <DialogDescription>
            {isUpdate
              ? t('Update the group name and remark.')
              : t('Create a group and pick users into it.')}
          </DialogDescription>
        </DialogHeader>

        <Form {...form}>
          <form
            id='user-group-form'
            onSubmit={form.handleSubmit(onSubmit)}
            className='space-y-4'
          >
            <FormField
              control={form.control}
              name='name'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Group Name')}</FormLabel>
                  <FormControl>
                    <Input {...field} />
                  </FormControl>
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
                    <Textarea rows={2} {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />

            {!isUpdate && (
              <FormField
                control={form.control}
                name='userIds'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Members')}</FormLabel>
                    <FormControl>
                      <UserPicker
                        enabled={props.open}
                        selected={field.value}
                        onChange={field.onChange}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            )}
          </form>
        </Form>

        <DialogFooter>
          <Button
            type='button'
            variant='outline'
            onClick={() => props.onOpenChange(false)}
            disabled={form.formState.isSubmitting}
          >
            {t('Cancel')}
          </Button>
          <Button
            type='submit'
            form='user-group-form'
            disabled={form.formState.isSubmitting}
          >
            {form.formState.isSubmitting ? t('Saving...') : submitLabel}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}