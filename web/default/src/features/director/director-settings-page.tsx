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
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { Card, CardContent } from '@/components/ui/card'
import {
  Select, SelectContent, SelectItem, SelectTrigger, SelectValue,
} from '@/components/ui/select'
import { Label } from '@/components/ui/label'
import { useAvailableModels } from '@/features/creative/use-available-models'
import { getDirectorSettings, updateDirectorSettings } from './api'

const capabilities = [
  ['text', 'textModel', 'Text Model'],
  ['image', 'imageModel', 'Image Model'],
  ['video', 'videoModel', 'Video Model'],
  ['audio', 'audioModel', 'Audio Model'],
] as const

function ModelField({ field, value, disabled, onChange }: {
  field: (typeof capabilities)[number]
  value: string
  disabled: boolean
  onChange: (value: string) => void
}) {
  const { t } = useTranslation()
  const { data = [], isPending, isError } = useAvailableModels(field[0])
  const placeholder = isPending
    ? t('Loading...')
    : isError
      ? t('Request failed')
      : data.length === 0
        ? t('No models available in this category')
        : t('Not selected')
  const selected = data.some((item) => item.value === value) ? value : null
  return (
    <div className='space-y-2.5 px-1 py-5 first:pt-2 last:pb-2'>
      <Label htmlFor={field[1]}>{t(field[2])}</Label>
      <Select items={data} value={selected} disabled={disabled || data.length === 0} onValueChange={(next) => next && onChange(next)}>
        <SelectTrigger id={field[1]} className='w-full rounded-full'>
          <SelectValue placeholder={placeholder} />
        </SelectTrigger>
        <SelectContent>
          {data.map(({ value, label }) => <SelectItem key={value} value={value}>{label}</SelectItem>)}
        </SelectContent>
      </Select>
    </div>
  )
}

export function DirectorSettingsPage() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const key = ['director-settings']
  const settings = useQuery({ queryKey: key, queryFn: getDirectorSettings })
  const update = useMutation({
    mutationFn: updateDirectorSettings,
    onSuccess: () => client.invalidateQueries({ queryKey: key }),
  })
  const current = settings.data?.data?.settings
  return (
    <div className='min-h-0 flex-1 overflow-y-auto px-4 py-5 sm:px-6 sm:py-6'>
      <h1 className='text-lg font-semibold'>{t('Model Settings')}</h1>
      <Card className='mx-auto mt-6 w-full max-w-2xl rounded-2xl sm:mt-8'>
        <CardContent className='divide-y'>
          {capabilities.map((field) => (
            <ModelField
              key={field[0]}
              field={field}
              value={current?.[field[1]] ?? ''}
              disabled={!current || update.isPending}
              onChange={(value) => update.mutate({ ...current, [field[1]]: value })}
            />
          ))}
        </CardContent>
      </Card>
    </div>
  )
}
