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
import { UserCheck } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'

import { updateUsersIdentityTag } from '../../api'
import { USER_IDENTITY_TAGS } from '../../constants'

interface UserIdentityDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  userIds: number[]
  /**
   * Tag shared by every targeted user ('' when they are all unclassified);
   * undefined when the selection is mixed, which forces an explicit choice.
   */
  currentTag?: string
  onSuccess?: () => void
}

/**
 * Admin-side identity tagging. The tag only decides which cost bucket the
 * holder's trial quota falls into on the funding dashboard (internal cost for
 * employees and testers, marketing cost for customer trials); it never moves
 * quota and never affects authorization.
 */
export function UserIdentityDialog(props: UserIdentityDialogProps) {
  const { t } = useTranslation()
  // Callers mount the dialog only while it is open, so the initial selection
  // never has to be re-synced when it reopens.
  const [selected, setSelected] = useState<string | undefined>(props.currentTag)
  const [isSubmitting, setIsSubmitting] = useState(false)

  const submit = async () => {
    if (props.userIds.length === 0 || selected === undefined) return
    setIsSubmitting(true)
    try {
      const result = await updateUsersIdentityTag(props.userIds, selected)
      if (!result.success) {
        toast.error(result.message || t('Failed to update identity'))
        return
      }
      toast.success(t('Identity updated'))
      props.onOpenChange(false)
      props.onSuccess?.()
    } catch (e: unknown) {
      toast.error(
        e instanceof Error ? e.message : t('Failed to update identity')
      )
    } finally {
      setIsSubmitting(false)
    }
  }

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent className='sm:max-w-[480px]'>
        <DialogHeader>
          <DialogTitle className='flex items-center gap-2'>
            <UserCheck className='h-5 w-5' />
            {t('Set Identity')}
          </DialogTitle>
          <DialogDescription>
            {t('{{count}} users selected', { count: props.userIds.length })}
          </DialogDescription>
        </DialogHeader>

        <div className='space-y-3'>
          <p className='text-muted-foreground text-xs'>
            {t(
              'The identity decides which cost bucket the trial quota of these users falls into on the funding dashboard. It never changes their quota or permissions.'
            )}
          </p>

          <RadioGroup
            value={selected}
            onValueChange={(value) => setSelected(value)}
          >
            {USER_IDENTITY_TAGS.map((tag) => (
              <Label
                key={tag.labelKey}
                htmlFor={`user-identity-${tag.value || 'unclassified'}`}
                className='hover:border-primary/40 has-data-[checked]:border-primary bg-card flex cursor-pointer items-center gap-3 rounded-lg border p-3 font-normal transition-all'
              >
                <RadioGroupItem
                  id={`user-identity-${tag.value || 'unclassified'}`}
                  value={tag.value}
                />
                <span className='text-sm'>{t(tag.labelKey)}</span>
              </Label>
            ))}
          </RadioGroup>
        </div>

        <DialogFooter>
          <Button
            variant='outline'
            disabled={isSubmitting}
            onClick={() => props.onOpenChange(false)}
          >
            {t('Cancel')}
          </Button>
          <Button
            disabled={
              isSubmitting ||
              props.userIds.length === 0 ||
              selected === undefined
            }
            onClick={() => void submit()}
          >
            {isSubmitting ? t('Saving...') : t('Confirm')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
