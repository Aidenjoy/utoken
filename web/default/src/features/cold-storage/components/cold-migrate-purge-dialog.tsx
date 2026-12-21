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
import { Loader2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

type ColdMigratePurgeDialogProps = {
  open: boolean
  pending: boolean
  onOpenChange: (open: boolean) => void
  onConfirm: (confirmText: string) => void
}

export function ColdMigratePurgeDialog(props: ColdMigratePurgeDialogProps) {
  const { t } = useTranslation()
  const [confirmText, setConfirmText] = useState('')

  useEffect(() => {
    if (props.open) setConfirmText('')
  }, [props.open])

  return (
    <AlertDialog open={props.open} onOpenChange={props.onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>
            {t('Delete migrated local rows?')}
          </AlertDialogTitle>
          <AlertDialogDescription>
            {t(
              'Only rows at or below the completed migration checkpoint whose full content matches the external cold database will be deleted locally. Mismatched rows and rows archived after the checkpoint are kept. This cannot be undone.'
            )}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <div className='space-y-2'>
          <Label htmlFor='cold-purge-confirm'>
            {t('Type DELETE to confirm')}
          </Label>
          <Input
            id='cold-purge-confirm'
            value={confirmText}
            onChange={(event) => {
              setConfirmText(event.target.value)
            }}
            placeholder='DELETE'
            autoComplete='off'
            disabled={props.pending}
          />
        </div>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={props.pending}>
            {t('Cancel')}
          </AlertDialogCancel>
          <AlertDialogAction
            disabled={confirmText !== 'DELETE' || props.pending}
            onClick={(event) => {
              event.preventDefault()
              props.onConfirm(confirmText)
            }}
          >
            {props.pending ? (
              <Loader2
                data-icon='inline-start'
                className='size-3.5 animate-spin'
                aria-hidden='true'
              />
            ) : null}
            {t('Delete local rows')}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
