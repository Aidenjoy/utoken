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

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import { cn } from '@/lib/utils'

interface DataUseConsentProps {
  checked: boolean
  onCheckedChange: (nextValue: boolean) => void
  className?: string
}

// 注册页数据使用与免责声明勾选：始终显示，勾选后才能提交注册。
// 声明全文通过弹窗展示，弹窗内「同意」可快捷完成勾选。
export function DataUseConsent({
  checked,
  onCheckedChange,
  className,
}: DataUseConsentProps) {
  const { t } = useTranslation()
  const [isDialogOpen, setIsDialogOpen] = useState(false)

  const clauses = [
    t(
      'This site is an API relay and technical service aggregation platform; the actual generated content is produced by upstream model service providers.'
    ),
    t(
      'To provide you with continuous, high-quality service, after security encryption processing and strict de-identification that prevents re-identification of any specific individual, we may use the inputs and corresponding outputs collected through the service for model training, service optimization, and related technical research. You agree to grant us a free, non-exclusive license worldwide to process such content.'
    ),
    t(
      'Generative AI outputs are probabilistic and may contain inaccurate or inappropriate content. They do not constitute professional advice; you should evaluate them independently and bear the risks of use.'
    ),
    t(
      'We are not liable for service interruptions or content differences caused by upstream service changes, network failures, or other factors beyond our control.'
    ),
    t(
      'If you do not agree with any part of this statement, please stop registering and using the service immediately.'
    ),
  ]

  return (
    <div
      className={cn(
        'border-border/60 bg-muted/40 flex items-start gap-3 rounded-md border p-3',
        className
      )}
    >
      <Checkbox
        id='data-use-consent'
        checked={checked}
        onCheckedChange={(value) => onCheckedChange(value === true)}
        className='mt-0.5'
      />
      <div className='text-muted-foreground text-left text-xs leading-5'>
        <Label
          htmlFor='data-use-consent'
          className='text-xs leading-5 font-normal'
        >
          {t('I have read and agree to the')}
        </Label>{' '}
        {/* 打开弹窗的按钮放在 label 之外，避免 label 内嵌套交互元素 */}
        <button
          type='button'
          className='text-primary align-baseline text-xs leading-5 hover:underline'
          onClick={() => setIsDialogOpen(true)}
        >
          {t('Data Use and Disclaimer')}
        </button>
      </div>

      <Dialog
        open={isDialogOpen}
        onOpenChange={setIsDialogOpen}
        title={t('Data Use and Disclaimer')}
        contentClassName='sm:max-w-lg'
        bodyClassName='space-y-3'
        footer={
          <>
            <Button
              type='button'
              variant='outline'
              onClick={() => setIsDialogOpen(false)}
            >
              {t('Close')}
            </Button>
            <Button
              type='button'
              onClick={() => {
                onCheckedChange(true)
                setIsDialogOpen(false)
              }}
            >
              {t('Agree')}
            </Button>
          </>
        }
      >
        <ol className='text-muted-foreground list-decimal space-y-3 pl-5 text-sm leading-6'>
          {clauses.map((clause) => (
            <li key={clause}>{clause}</li>
          ))}
        </ol>
      </Dialog>
    </div>
  )
}
