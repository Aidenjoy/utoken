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
import { CalendarDays } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'

import { UpstreamDiscountsTable } from './components/upstream-discounts-table'
import { UpstreamHolidayDialog } from './components/upstream-holiday-dialog'

export function UpstreamDiscounts() {
  const { t } = useTranslation()
  const [holidayOpen, setHolidayOpen] = useState(false)
  return (
    <SectionPageLayout fixedContent>
      <SectionPageLayout.Title>
        {t('Channel Discounts')}
      </SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        <Button variant='outline' onClick={() => setHolidayOpen(true)}>
          <CalendarDays className='size-4' />
          {t('Holiday Calendar')}
        </Button>
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <UpstreamDiscountsTable />
      </SectionPageLayout.Content>
      <UpstreamHolidayDialog
        open={holidayOpen}
        onOpenChange={setHolidayOpen}
      />
    </SectionPageLayout>
  )
}
