import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Eraser, LayoutGrid } from 'lucide-react'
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
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { SECTION_PAGE_TITLE_CLASS } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { useWorkbenchModels } from '@/features/workbench/use-workbench-models'
import { buildImageSize } from '@/lib/image-size'
import { useAuthStore } from '@/stores/auth-store'

import { generateWorkbenchBatch } from './api'
import { ChipGroup } from './components/chip-group'
import { FreeShowcase } from './components/free-showcase'
import { GenerateBar } from './components/generate-bar'
import { ResultPanel, type ResultPhase } from './components/result-panel'
import { UploadTile } from './components/upload-tile'
import {
  ACTION_MAX,
  createDefaultTryOnConfig,
  GARMENT_PLUS_DETAIL_MAX,
  TRY_ON_RATIOS,
  TRY_ON_SIZES,
} from './constants'
import { buildTryOnRequest } from './lib/prompt'
import {
  loadTryOnResults,
  readTryOnHistory,
  saveTryOnHistory,
  type TryOnHistory,
} from './lib/try-on-history'
import type { TryOnConfig } from './types'

/**
 * Free try-on workbench: upload garment/model/pose materials on the left,
 * generation results on the right. One page per try-on product line; this is
 * the single-garment "free" variant.
 */
export function TryOnPage() {
  const userId = useAuthStore((state) => state.auth.user?.id) ?? 0
  return <FreeTryOn key={userId} userId={userId} />
}

/** 换号时重建整个工作区，旧会话的异步回包不能覆盖当前结果。 */
function FreeTryOn({ userId }: { userId: number }) {
  const { t } = useTranslation()
  const [history] = useState(() => readTryOnHistory(userId))
  const [showHistory, setShowHistory] = useState(history !== null)
  const [config, setConfig] = useState<TryOnConfig>(() => {
    const next = createDefaultTryOnConfig()
    if (history) {
      next.count = history.count
      next.size = history.size
      next.ratio = history.ratio
    }
    return next
  })
  const [phase, setPhase] = useState<ResultPhase>('idle')
  const [results, setResults] = useState<string[]>([])
  const [error, setError] = useState('')
  const isLoading = phase === 'loading'

  const { options: imageModelOptions, legacyDefault } = useWorkbenchModels()
  const restored = useQuery({
    queryKey: ['workbench', 'free-try-on', userId, history?.batch],
    enabled: showHistory,
    queryFn: ({ signal }) =>
      loadTryOnResults(
        userId,
        history,
        [t('Free Try-On'), t('Free Try-On', { lng: 'zh' }), 'Free Try-On'],
        signal
      ),
    retry: false,
    refetchOnWindowFocus: false,
    gcTime: 0,
  })
  const previous = showHistory && phase === 'idle' ? restored.data : undefined
  const showPrevious = Boolean(previous?.length)

  useEffect(() => {
    // 恢复成片不等于选择了新任务的计费主体。仅全新表单沿用原先的个人模型默认值。
    if (
      config.imageModel ||
      !legacyDefault ||
      history ||
      showPrevious ||
      restored.isFetching
    ) {
      return
    }
    setConfig((prev) => ({ ...prev, imageModel: legacyDefault }))
  }, [
    config.imageModel,
    history,
    legacyDefault,
    restored.isFetching,
    showPrevious,
  ])

  const update = <K extends keyof TryOnConfig>(
    key: K,
    value: TryOnConfig[K]
  ) => {
    if (isLoading) return
    setConfig((prev) => ({ ...prev, [key]: value }))
  }

  const garmentBudgetLeft =
    GARMENT_PLUS_DETAIL_MAX - config.garments.length - config.details.length

  const handleGenerate = async () => {
    if (isLoading) return
    if (config.garments.length === 0) {
      toast.error(t('Upload at least one garment image'))
      return
    }
    if (!config.imageModel) {
      toast.error(t('Select an image model'))
      return
    }
    const { prompt, images } = buildTryOnRequest(config)
    setShowHistory(false)
    setPhase('loading')
    setError('')
    setResults([])
    const generated: string[] = []
    const snapshot: TryOnHistory = {
      batch: Date.now().toString(36),
      size: config.size,
      ratio: config.ratio,
      count: config.count,
      orders: [],
      assets: [],
    }
    try {
      await generateWorkbenchBatch(
        'try-on',
        t('Free Try-On'),
        [
          {
            model: config.imageModel,
            prompt,
            size: buildImageSize(config.size, config.ratio),
            n: config.count,
            watermark: false,
            image: images.length === 1 ? images[0] : images,
          },
        ],
        (url, _request, orderId, assetId) => {
          if (orderId) snapshot.orders.push(orderId)
          if (assetId) snapshot.assets.push(assetId)
          saveTryOnHistory(userId, snapshot)
          generated.push(url)
          setResults([...generated])
        },
        undefined,
        undefined,
        (ids) => {
          // 旧库的成片异步登记结束后，不能覆盖已清空或更新的本标签页快照。
          if (readTryOnHistory(userId)?.batch !== snapshot.batch) return
          snapshot.assets = ids
          saveTryOnHistory(userId, snapshot)
        }
      )
      setPhase('done')
    } catch (generateError) {
      const message =
        generateError instanceof Error
          ? generateError.message
          : t('Generation failed, please retry')
      setError(message)
      setPhase(generated.length > 0 ? 'done' : 'error')
      toast.error(message)
    }
  }

  const handleClear = () => {
    if (isLoading) return
    setConfig((prev) => ({
      ...createDefaultTryOnConfig(),
      imageModel: prev.imageModel,
    }))
    saveTryOnHistory(userId, null)
    setShowHistory(false)
    setPhase('idle')
    setResults([])
    setError('')
  }

  const resolutionOptions = TRY_ON_SIZES.map((size) => ({
    label: size,
    value: size,
  }))
  const ratioOptions = TRY_ON_RATIOS.map((option) => ({
    ...option,
    label: option.value === 'smart' ? t('Smart') : option.label,
  }))
  const modelOptions = imageModelOptions

  return (
    <div className='flex min-h-0 flex-1 flex-col gap-4 p-4 lg:p-6'>
      <header className='flex flex-wrap items-center justify-between gap-3'>
        <h1 className={SECTION_PAGE_TITLE_CLASS}>{t('Free Try-On')}</h1>
        <Button
          variant='outline'
          size='sm'
          render={<Link to='/director/assets' />}
        >
          <LayoutGrid className='size-4' />
          {t('Asset Library')}
        </Button>
      </header>

      <div className='grid min-h-0 flex-1 gap-4 overflow-y-auto xl:grid-cols-2 xl:grid-rows-1 xl:overflow-hidden'>
        <fieldset
          disabled={isLoading}
          className='min-w-0 space-y-4 xl:min-h-0 xl:overflow-y-auto'
        >
          <section className='border-border bg-card space-y-3 rounded-lg border p-4'>
            <UploadTile
              label={t('Garment images')}
              badge={t('Garment + detail up to 10 images')}
              hint={t(
                'Front and back shots of the garment on a plain background work best.'
              )}
              max={Math.max(garmentBudgetLeft, 0)}
              multiple
              value={config.garments}
              onChange={(next) => update('garments', next)}
            />
            <label className='flex items-center gap-2 px-1 text-sm'>
              <Checkbox
                checked={config.intimateApparel}
                onCheckedChange={(checked) =>
                  update('intimateApparel', checked === true)
                }
              />
              {t('The uploaded garment is underwear, swimwear or lingerie')}
            </label>
            <div className='grid gap-3 sm:grid-cols-3'>
              <UploadTile
                label={t('Reference images')}
                badge={t('Optional')}
                hint={t(
                  'Borrows composition, camera angle and lighting from this shot.'
                )}
                max={1}
                value={config.references}
                onChange={(next) => update('references', next)}
              />
              <UploadTile
                label={t('Model image')}
                hint={t('Soft-light frontal photos work best')}
                max={1}
                value={config.model ? [config.model] : []}
                onChange={(next) => update('model', next[0] ?? null)}
              />
              <UploadTile
                label={t('Scene image')}
                badge={t('Optional')}
                hint={t('Stage, indoor or other background environment shots.')}
                max={1}
                value={config.scene ? [config.scene] : []}
                onChange={(next) => update('scene', next[0] ?? null)}
              />
            </div>
            <div className='grid gap-3 sm:grid-cols-2'>
              <UploadTile
                label={t('Detail images')}
                badge={t('Optional')}
                hint={t(
                  'Accessory, fabric or special-design close-ups raise output fidelity.'
                )}
                max={Math.max(garmentBudgetLeft, 0)}
                multiple
                value={config.details}
                onChange={(next) => update('details', next)}
              />
              <UploadTile
                label={t('Pose reference images')}
                badge={t('Optional')}
                hint={t(
                  'Borrow pose and action only; without them the reference composition is used.'
                )}
                max={ACTION_MAX}
                multiple
                value={config.actions}
                onChange={(next) => update('actions', next)}
              />
            </div>
            <label className='flex items-start gap-2 px-1 text-sm'>
              <Checkbox
                checked={config.naturalVariation}
                onCheckedChange={(checked) =>
                  update('naturalVariation', checked === true)
                }
              />
              <span>
                <span className='font-medium'>
                  {t('Natural pose and expression variation')}
                </span>
                <span className='text-muted-foreground block text-xs'>
                  {t(
                    'When on, pose and expression must differ naturally from the reference images; when off, the reference framing is reproduced strictly.'
                  )}
                </span>
              </span>
            </label>
          </section>

          <section className='border-border bg-card space-y-4 rounded-lg border p-4'>
            <ChipGroup
              label={t('Resolution')}
              options={resolutionOptions}
              value={config.size}
              onChange={(value) => update('size', value)}
            />
            <ChipGroup
              label={t('Aspect ratio')}
              options={ratioOptions}
              value={config.ratio}
              onChange={(value) => update('ratio', value)}
            />
            <div className='flex justify-end'>
              <Button variant='outline' size='sm' onClick={handleClear}>
                <Eraser className='size-4' />
                {t('Clear')}
              </Button>
            </div>
          </section>

          <GenerateBar
            modelOptions={modelOptions}
            imageModel={config.imageModel}
            onModelChange={(value) => update('imageModel', value)}
            count={config.count}
            onCountChange={(value) => update('count', value)}
            loading={isLoading}
            disabled={config.garments.length === 0}
            onGenerate={() => void handleGenerate()}
          />
        </fieldset>

        <div className='flex min-w-0 flex-col xl:min-h-0 xl:overflow-y-auto'>
          {phase === 'idle' && !showPrevious ? (
            <FreeShowcase />
          ) : (
            <ResultPanel
              progressive
              phase={showPrevious ? 'done' : phase}
              results={showPrevious ? (previous ?? []) : results}
              notice={showPrevious ? t('Generation history') : undefined}
              error={error}
              count={config.count}
            />
          )}
        </div>
      </div>
    </div>
  )
}
