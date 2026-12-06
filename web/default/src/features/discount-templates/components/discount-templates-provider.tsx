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
import React, { useState } from 'react'

import useDialogState from '@/hooks/use-dialog'

import type { DiscountTemplate, DiscountTemplatesDialogType } from '../types'

type DiscountTemplatesContextType = {
  open: DiscountTemplatesDialogType | null
  setOpen: (str: DiscountTemplatesDialogType | null) => void
  currentRow: DiscountTemplate | null
  setCurrentRow: React.Dispatch<React.SetStateAction<DiscountTemplate | null>>
  refreshTrigger: number
  triggerRefresh: () => void
}

const DiscountTemplatesContext =
  React.createContext<DiscountTemplatesContextType | null>(null)

export function DiscountTemplatesProvider({
  children,
}: {
  children: React.ReactNode
}) {
  const [open, setOpen] = useDialogState<DiscountTemplatesDialogType>(null)
  const [currentRow, setCurrentRow] = useState<DiscountTemplate | null>(null)
  const [refreshTrigger, setRefreshTrigger] = useState(0)

  const triggerRefresh = () => setRefreshTrigger((prev) => prev + 1)

  return (
    <DiscountTemplatesContext
      value={{
        open,
        setOpen,
        currentRow,
        setCurrentRow,
        refreshTrigger,
        triggerRefresh,
      }}
    >
      {children}
    </DiscountTemplatesContext>
  )
}

// eslint-disable-next-line react-refresh/only-export-components
export const useDiscountTemplates = () => {
  const context = React.useContext(DiscountTemplatesContext)

  if (!context) {
    throw new Error(
      'useDiscountTemplates has to be used within <DiscountTemplatesProvider>'
    )
  }

  return context
}
