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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'

import { deleteDiscountTemplate } from '../api'
import { DiscountTemplateEditor } from './discount-template-editor'
import { DiscountTemplateUsersDialog } from './discount-template-users-dialog'
import { useDiscountTemplates } from './discount-templates-provider'

export function DiscountTemplatesDialogs() {
  const { t } = useTranslation()
  const { open, setOpen, currentRow, triggerRefresh } = useDiscountTemplates()
  const [isDeleting, setIsDeleting] = useState(false)

  const handleDelete = async () => {
    if (!currentRow) return
    setIsDeleting(true)
    try {
      const result = await deleteDiscountTemplate(currentRow.id)
      if (result.success) {
        toast.success(t('Discount template deleted'))
        setOpen(null)
        triggerRefresh()
      } else {
        toast.error(result.message || t('Failed to delete discount template'))
      }
    } finally {
      setIsDeleting(false)
    }
  }

  let editorMode: 'create' | 'edit' | 'duplicate' = 'create'
  if (open === 'edit') editorMode = 'edit'
  else if (open === 'duplicate') editorMode = 'duplicate'

  return (
    <>
      <DiscountTemplateEditor
        open={open === 'create' || open === 'edit' || open === 'duplicate'}
        onOpenChange={(isOpen) => !isOpen && setOpen(null)}
        template={open === 'create' ? null : currentRow}
        mode={editorMode}
        onSuccess={triggerRefresh}
      />
      <ConfirmDialog
        destructive
        open={open === 'delete' && !!currentRow}
        onOpenChange={(isOpen) => !isOpen && setOpen(null)}
        handleConfirm={handleDelete}
        isLoading={isDeleting}
        className='max-w-md'
        title={t('Delete Discount Template?')}
        desc={t(
          'Deleting {{name}} does not change discounts already saved on users.',
          { name: currentRow?.name ?? '' }
        )}
        confirmText={t('Delete')}
      />
      <DiscountTemplateUsersDialog
        open={open === 'assign-users' && !!currentRow}
        onOpenChange={(isOpen) => !isOpen && setOpen(null)}
        template={currentRow}
        onSuccess={triggerRefresh}
      />
    </>
  )
}
