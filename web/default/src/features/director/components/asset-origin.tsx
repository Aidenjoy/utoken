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
import { useTranslation } from 'react-i18next'

import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'

import type { AssetOrigin } from '../types'

/** 展示与筛选共用来源字典。未识别的服务端操作保留原始标识，便于精确查询。 */
function useOriginLabels() {
  const { t } = useTranslation()
  const sourceModule = {
    'video-factory': t('Video Factory'),
    'try-on': t('Model Styling'),
    'viral-hero': t('Viral Hero Image'),
    'viral-design': t('Viral Design'),
    'asset-library': t('Asset Library'),
    'smart-assets': t('Smart assets'),
    'virtual-portrait': t('Virtual portrait'),
    'desktop-canvas': t('Desktop canvas'),
    workbench: t('Workbench'),
    unknown: t('Unknown'),
  }
  const sourceType = {
    upload: t('Upload'),
    ai_generated: t('AI generated'),
    external_import: t('External import'),
    rendered: t('Render or export'),
    derived: t('Derived asset'),
    copied: t('Copy'),
    system_generated: t('System generated'),
    unknown: t('Unknown'),
  }
  const sourceClient = {
    web: t('Web app'),
    desktop: t('Desktop app'),
    api: t('API'),
    system: t('System'),
    unknown: t('Unknown'),
  }
  const sourceAction = {
    try_on_generate: `${sourceModule['try-on']} · ${t('Generate Image')}`,
    try_on_upload: `${sourceModule['try-on']} · ${t('Upload')}`,
    viral_hero_generate: `${sourceModule['viral-hero']} · ${t('Generate Image')}`,
    viral_hero_upload: `${sourceModule['viral-hero']} · ${t('Upload')}`,
    viral_design_generate: `${sourceModule['viral-design']} · ${t('Generate Image')}`,
    viral_design_upload: `${sourceModule['viral-design']} · ${t('Upload')}`,
    workbench_generate: t('Generate Image'),
    workbench_upload: t('Upload image'),
    character_image_generate: `${t('Character')} · ${t('Generate Image')}`,
    scene_image_generate: `${t('Scene')} · ${t('Generate Image')}`,
    prop_image_generate: `${t('Prop')} · ${t('Generate Image')}`,
    storyboard_frame_generate: `${t('Storyboard')} · ${t('Generate Image')}`,
    storyboard_video_generate: `${t('Storyboard')} · ${t('Generate Video')}`,
    video_export: t('Video export'),
    library_upload: t('Upload'),
    library_import: t('External import'),
    legacy: t('Legacy asset'),
    unknown: t('Unknown'),
  }
  return { sourceModule, sourceType, sourceClient, sourceAction }
}

/** 来源仅由服务端返回。筛选参数不会随素材上传请求发送。 */
export function AssetOriginFilters(props: {
  value: AssetOrigin
  onChange: (next: AssetOrigin) => void
}) {
  const { t } = useTranslation()
  const labels = useOriginLabels()
  const filters = {
    sourceModule: t('All source modules'),
    sourceType: t('All creation methods'),
    sourceClient: t('All clients'),
  }
  return (
    <>
      {(Object.keys(filters) as (keyof typeof filters)[]).map((field) => (
        <Select
          key={field}
          value={props.value[field] || '__all__'}
          onValueChange={(value) =>
            props.onChange({
              ...props.value,
              [field]: value === '__all__' ? undefined : value || undefined,
            })
          }
        >
          <SelectTrigger aria-label={filters[field]} className='max-w-full'>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value='__all__'>{filters[field]}</SelectItem>
            {Object.entries(labels[field]).map(([value, label]) => (
              <SelectItem key={value} value={value}>
                {label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      ))}
      <Input
        className='w-48 max-w-full'
        type='search'
        list='asset-source-actions'
        aria-label={t('Source action')}
        placeholder={t('Source action')}
        maxLength={96}
        value={props.value.sourceAction ?? ''}
        onChange={(e) =>
          props.onChange({
            ...props.value,
            sourceAction: e.target.value.trim() || undefined,
          })
        }
      />
      <datalist id='asset-source-actions'>
        {Object.entries(labels.sourceAction).map(([value, label]) => (
          <option key={value} value={value} label={label} />
        ))}
      </datalist>
    </>
  )
}

/** 保持业务场景和原始来源分离，不能根据分类或 URL 猜测历史素材来源。 */
export function AssetOriginSummary(props: { asset: AssetOrigin }) {
  const { t } = useTranslation()
  const labels = useOriginLabels()
  const label = (field: keyof AssetOrigin) => {
    const code = props.asset[field] || 'unknown'
    const options: Record<string, string> = labels[field]
    return Object.hasOwn(options, code) ? options[code] : code
  }
  const summary = [
    label('sourceModule'),
    label('sourceType'),
    label('sourceClient'),
  ].join(' · ')
  const action = props.asset.sourceAction
  return (
    <details className='text-muted-foreground text-xs'>
      <summary className='cursor-pointer break-words' title={summary}>
        {summary}
      </summary>
      <div className='mt-1 break-words'>
        {t('Source action')} · {label('sourceAction')}
        {action && action !== label('sourceAction') && (
          <code className='block break-all select-all'>{action}</code>
        )}
      </div>
    </details>
  )
}
