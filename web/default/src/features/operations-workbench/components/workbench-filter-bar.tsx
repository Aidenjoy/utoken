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
import { RotateCcw, Search } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { CompactDateTimeRangePicker } from '@/features/usage-logs/components/compact-date-time-range-picker'

export interface WorkbenchRangeDraft {
  start?: Date
  end?: Date
}

interface WorkbenchFilterBarProps {
  draft: WorkbenchRangeDraft
  onDraftChange: (draft: WorkbenchRangeDraft) => void
  onQuery: () => void
  onReset: () => void
}

export function WorkbenchFilterBar(props: WorkbenchFilterBarProps) {
  const { t } = useTranslation()
  const isAllTime = !props.draft.start && !props.draft.end

  return (
    <div className='border-border/60 bg-card rounded-xl border p-3 shadow-xs'>
      <div className='flex flex-wrap items-center gap-2'>
        <CompactDateTimeRangePicker
          start={props.draft.start}
          end={props.draft.end}
          onChange={({ start, end }) => props.onDraftChange({ start, end })}
        />
        {isAllTime && (
          <span className='text-muted-foreground text-xs'>{t('All Time')}</span>
        )}
        <div className='ml-auto flex items-center gap-2'>
          <Button variant='ghost' size='sm' onClick={props.onReset}>
            <RotateCcw />
            {t('Reset')}
          </Button>
          <Button size='sm' onClick={props.onQuery}>
            <Search />
            {t('Query')}
          </Button>
        </div>
      </div>
      <p className='text-muted-foreground mt-2 text-xs'>
        {t(
          'Revenue is personal cash consumption plus enterprise pool spend. Coupons and subscription points are never revenue, and enterprise counts only pool-paid requests.'
        )}
      </p>
    </div>
  )
}
