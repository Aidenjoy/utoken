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
import { zodResolver } from '@hookform/resolvers/zod'
import { AlertTriangle, Save } from 'lucide-react'
import {
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useState,
} from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { sideDrawerContentClassName } from '@/components/drawer-layout'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Field,
  FieldDescription,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
} from '@/components/ui/input-group'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { cn } from '@/lib/utils'

import {
  EMPTY_LANE_ENABLED,
  EMPTY_LANE_PRICES,
  HAPPYWAN_RESOLUTIONS,
  SEEDANCE_RESOLUTIONS,
  WAN_RESOLUTIONS,
  buildPreviewRows,
  createInitialLaneState,
  createModelPricingSchema,
  emptyHappyWanPrices,
  emptySeedancePrices,
  emptySeedreamPrices,
  emptyWanPrices,
  hasValue,
  laneConfigs,
  numericDraftRegex,
  parseHappyWanConfig,
  parseSeedanceConfig,
  parseSeedreamConfig,
  parseWanConfig,
  ratioFieldByLane,
  serializeHappyWanConfig,
  serializeSeedanceConfig,
  serializeSeedreamConfig,
  serializeWanConfig,
  toNumberOrNull,
  type HappyWanPriceForm,
  type HappyWanResolution,
  type LaneKey,
  type ModelPricingFormValues,
  type ModelRatioData,
  type PricingMode,
  type SeedancePriceForm,
  type SeedanceResolution,
  type SeedreamPriceForm,
  type WanPriceForm,
  type WanResolution,
} from './model-pricing-core'
import { PriceInput, PriceLane } from './model-pricing-inputs'
import { formatPricingNumber } from './pricing-format'
import { TieredPricingEditor } from './tiered-pricing-editor'

export type { ModelRatioData } from './model-pricing-core'

type ModelPricingSheetProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  editData?: ModelRatioData | null
  // 当前定价表中已存在的模型名，用于改名/新增时的重名校验。
  existingNames?: string[]
  onSave?: () => void | Promise<void>
  isSaving?: boolean
}

type ModelPricingEditorPanelProps = Omit<
  ModelPricingSheetProps,
  'open' | 'onOpenChange'
> & {
  className?: string
}

export type ModelPricingEditorPanelHandle = {
  commitDraft: () => Promise<ModelRatioData | null>
}

// 已保存的计费模式回显为编辑器页签；未识别或未设置时按是否有固定价回退。
function resolvePricingMode(editData: ModelRatioData): PricingMode {
  switch (editData.billingMode) {
    case 'tiered_expr':
    case 'wan':
    case 'happywan':
    case 'seedance':
    case 'seedream':
      return editData.billingMode
    default:
      return editData.price ? 'per-request' : 'per-token'
  }
}

export const ModelPricingSheet = forwardRef<
  ModelPricingEditorPanelHandle,
  ModelPricingSheetProps
>(function ModelPricingSheet(
  { open, onOpenChange, editData, existingNames, onSave, isSaving },
  ref
) {
  const { t } = useTranslation()
  const title = editData ? t('Edit model pricing') : t('Add model pricing')
  const description = editData?.name || t('New model')

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        side='right'
        className={sideDrawerContentClassName('sm:max-w-2xl')}
      >
        <SheetHeader className='sr-only'>
          <SheetTitle>{title}</SheetTitle>
          <SheetDescription>{description}</SheetDescription>
        </SheetHeader>
        <ModelPricingEditorPanel
          ref={ref}
          editData={editData}
          existingNames={existingNames}
          onSave={onSave}
          isSaving={isSaving}
          className='h-full rounded-none border-0'
        />
      </SheetContent>
    </Sheet>
  )
})

export const ModelPricingEditorPanel = forwardRef<
  ModelPricingEditorPanelHandle,
  ModelPricingEditorPanelProps
>(function ModelPricingEditorPanel(
  { editData, existingNames, className, onSave, isSaving },
  ref
) {
  const { t } = useTranslation()
  const [pricingMode, setPricingMode] = useState<PricingMode>('per-token')
  const [promptPrice, setPromptPrice] = useState('')
  const [lanePrices, setLanePrices] = useState<Record<LaneKey, string>>({
    ...EMPTY_LANE_PRICES,
  })
  const [laneEnabled, setLaneEnabled] = useState<Record<LaneKey, boolean>>({
    ...EMPTY_LANE_ENABLED,
  })
  const [billingExpr, setBillingExpr] = useState('')
  const [requestRuleExpr, setRequestRuleExpr] = useState('')
  const [seedancePrices, setSeedancePrices] = useState<SeedancePriceForm>(
    emptySeedancePrices()
  )
  const [seedreamPrices, setSeedreamPrices] = useState<SeedreamPriceForm>(
    emptySeedreamPrices()
  )
  const [wanPrices, setWanPrices] = useState<WanPriceForm>(emptyWanPrices())
  const [happyWanPrices, setHappyWanPrices] = useState<HappyWanPriceForm>(
    emptyHappyWanPrices()
  )
  const [editorReloadToken, setEditorReloadToken] = useState(0)
  const isEditMode = !!editData

  const form = useForm<ModelPricingFormValues>({
    resolver: zodResolver(createModelPricingSchema(t)),
    defaultValues: {
      name: '',
      price: '',
      ratio: '',
      cacheRatio: '',
      createCacheRatio: '',
      completionRatio: '',
      imageRatio: '',
      audioRatio: '',
      audioCompletionRatio: '',
    },
  })

  useEffect(() => {
    const nextLaneState = createInitialLaneState(editData)

    if (editData) {
      form.reset({
        name: editData.name,
        price: editData.price || '',
        ratio: editData.ratio || '',
        cacheRatio: editData.cacheRatio || '',
        createCacheRatio: editData.createCacheRatio || '',
        completionRatio: editData.completionRatio || '',
        imageRatio: editData.imageRatio || '',
        audioRatio: editData.audioRatio || '',
        audioCompletionRatio: editData.audioCompletionRatio || '',
      })
      setPricingMode(resolvePricingMode(editData))
      setBillingExpr(editData.billingExpr || '')
      setRequestRuleExpr(editData.requestRuleExpr || '')
      setSeedancePrices(parseSeedanceConfig(editData.seedanceConfig))
      setSeedreamPrices(parseSeedreamConfig(editData.seedreamConfig))
      setWanPrices(parseWanConfig(editData.wanConfig))
      setHappyWanPrices(parseHappyWanConfig(editData.happyWanConfig))
    } else {
      form.reset({
        name: '',
        price: '',
        ratio: '',
        cacheRatio: '',
        createCacheRatio: '',
        completionRatio: '',
        imageRatio: '',
        audioRatio: '',
        audioCompletionRatio: '',
      })
      setPricingMode('per-token')
      setBillingExpr('')
      setRequestRuleExpr('')
      setSeedancePrices(emptySeedancePrices())
      setSeedreamPrices(emptySeedreamPrices())
      setWanPrices(emptyWanPrices())
      setHappyWanPrices(emptyHappyWanPrices())
    }

    setPromptPrice(nextLaneState.promptPrice)
    setLanePrices(nextLaneState.prices)
    setLaneEnabled(nextLaneState.enabled)
    setEditorReloadToken((token) => token + 1)
  }, [editData, form])

  const setFormValue = (field: keyof ModelPricingFormValues, value: string) => {
    form.setValue(field, value, {
      shouldDirty: true,
      shouldValidate: true,
    })
  }

  const deriveLaneRatio = (
    lane: LaneKey,
    price: string,
    nextPromptPrice = promptPrice,
    nextLanePrices = lanePrices
  ) => {
    const priceNumber = toNumberOrNull(price)
    if (priceNumber === null) return ''

    if (lane === 'audioOutput') {
      const audioInputPrice = toNumberOrNull(nextLanePrices.audioInput)
      if (audioInputPrice === null || audioInputPrice === 0) return ''
      return formatPricingNumber(priceNumber / audioInputPrice)
    }

    const inputPrice = toNumberOrNull(nextPromptPrice)
    if (inputPrice === null || inputPrice === 0) return ''
    return formatPricingNumber(priceNumber / inputPrice)
  }

  const syncLaneRatios = (
    nextPromptPrice = promptPrice,
    nextLanePrices = lanePrices,
    nextLaneEnabled = laneEnabled
  ) => {
    const inputPrice = toNumberOrNull(nextPromptPrice)
    setFormValue(
      'ratio',
      inputPrice !== null ? formatPricingNumber(inputPrice / 2) : ''
    )

    laneConfigs.forEach(({ key }) => {
      const ratioField = ratioFieldByLane[key]
      if (!nextLaneEnabled[key]) {
        setFormValue(ratioField, '')
        return
      }
      setFormValue(
        ratioField,
        deriveLaneRatio(
          key,
          nextLanePrices[key],
          nextPromptPrice,
          nextLanePrices
        )
      )
    })
  }

  const handlePromptPriceChange = (value: string) => {
    if (!numericDraftRegex.test(value)) return
    setPromptPrice(value)
    syncLaneRatios(value, lanePrices, laneEnabled)
  }

  const handleLanePriceChange = (lane: LaneKey, value: string) => {
    if (!numericDraftRegex.test(value)) return
    const nextLanePrices = { ...lanePrices, [lane]: value }
    setLanePrices(nextLanePrices)

    if (laneEnabled[lane]) {
      setFormValue(
        ratioFieldByLane[lane],
        deriveLaneRatio(lane, value, promptPrice, nextLanePrices)
      )
    }

    if (lane === 'audioInput' && laneEnabled.audioOutput) {
      setFormValue(
        'audioCompletionRatio',
        deriveLaneRatio(
          'audioOutput',
          nextLanePrices.audioOutput,
          promptPrice,
          nextLanePrices
        )
      )
    }
  }

  const handleLaneToggle = (lane: LaneKey, checked: boolean) => {
    const nextEnabled = { ...laneEnabled, [lane]: checked }
    let nextPrices = lanePrices

    if (!checked) {
      nextPrices = { ...nextPrices, [lane]: '' }
      setFormValue(ratioFieldByLane[lane], '')
      if (lane === 'audioInput') {
        nextEnabled.audioOutput = false
        nextPrices.audioOutput = ''
        setFormValue('audioCompletionRatio', '')
      }
    }

    setLaneEnabled(nextEnabled)
    setLanePrices(nextPrices)

    if (checked) {
      setFormValue(
        ratioFieldByLane[lane],
        deriveLaneRatio(lane, nextPrices[lane], promptPrice, nextPrices)
      )
    }
  }

  const handleModeChange = (value: string) => {
    const nextMode = value as PricingMode
    setPricingMode(nextMode)
    if (nextMode === 'tiered_expr' && !billingExpr) {
      setBillingExpr('tier("base", p * 0 + c * 0)')
    }
  }

  const handleSeedancePriceChange = useCallback(
    (
      res: SeedanceResolution,
      field: 'withVideo' | 'withoutVideo',
      value: string
    ) => {
      if (!numericDraftRegex.test(value)) return
      setSeedancePrices((prev) => ({
        ...prev,
        [res]: { ...prev[res], [field]: value },
      }))
    },
    []
  )

  const handleSeedreamPriceChange = useCallback(
    (field: 'inputImagePrice' | 'outputImagePrice', value: string) => {
      if (!numericDraftRegex.test(value)) return
      setSeedreamPrices((prev) => ({ ...prev, [field]: value }))
    },
    []
  )

  const handleWanPriceChange = useCallback(
    (res: WanResolution, value: string) => {
      if (!numericDraftRegex.test(value)) return
      setWanPrices((prev) => ({ ...prev, [res]: value }))
    },
    []
  )

  const handleHappyWanPriceChange = useCallback(
    (res: HappyWanResolution, field: 'input' | 'output', value: string) => {
      if (!numericDraftRegex.test(value)) return
      setHappyWanPrices((prev) => ({
        ...prev,
        [res]: { ...prev[res], [field]: value },
      }))
    },
    []
  )

  const watchedValues = form.watch()
  const previewRows = useMemo(
    () =>
      buildPreviewRows(
        watchedValues,
        pricingMode,
        billingExpr,
        requestRuleExpr,
        promptPrice,
        lanePrices,
        laneEnabled,
        seedancePrices,
        seedreamPrices,
        wanPrices,
        happyWanPrices,
        t
      ),
    [
      billingExpr,
      happyWanPrices,
      laneEnabled,
      lanePrices,
      pricingMode,
      promptPrice,
      requestRuleExpr,
      seedancePrices,
      seedreamPrices,
      t,
      wanPrices,
      watchedValues,
    ]
  )

  const warnings = useMemo(() => {
    const nextWarnings: string[] = []
    const hasConflict =
      !!editData?.price &&
      [
        editData.ratio,
        editData.completionRatio,
        editData.cacheRatio,
        editData.createCacheRatio,
        editData.imageRatio,
        editData.audioRatio,
        editData.audioCompletionRatio,
      ].some(hasValue)

    if (hasConflict) {
      nextWarnings.push(
        t(
          'This model has both fixed-price and token-price settings. Saving the current mode will rewrite the conflicting fields.'
        )
      )
    }

    if (
      pricingMode === 'per-token' &&
      toNumberOrNull(promptPrice) === null &&
      laneConfigs.some(
        ({ key }) => laneEnabled[key] && hasValue(lanePrices[key])
      )
    ) {
      nextWarnings.push(
        t('Input price is required before saving dependent prices.')
      )
    }

    if (
      pricingMode === 'per-token' &&
      laneEnabled.audioOutput &&
      !hasValue(lanePrices.audioInput)
    ) {
      nextWarnings.push(t('Audio output price requires an audio input price.'))
    }

    return nextWarnings
  }, [editData, laneEnabled, lanePrices, pricingMode, promptPrice, t])

  const validatePricingValues = useCallback(() => {
    if (
      pricingMode === 'per-token' &&
      toNumberOrNull(promptPrice) === null &&
      laneConfigs.some(
        ({ key }) => laneEnabled[key] && hasValue(lanePrices[key])
      )
    ) {
      form.setError('ratio', {
        message: t('Input price is required before saving dependent prices.'),
      })
      return false
    }

    if (
      pricingMode === 'per-token' &&
      laneEnabled.audioOutput &&
      !hasValue(lanePrices.audioInput)
    ) {
      form.setError('audioRatio', {
        message: t('Audio output price requires an audio input price.'),
      })
      return false
    }

    return true
  }, [form, laneEnabled, lanePrices, pricingMode, promptPrice, t])

  const buildSubmitData = useCallback(
    (values: ModelPricingFormValues) => {
      const data: ModelRatioData = {
        name: values.name.trim(),
        billingMode: pricingMode,
        price: values.price || '',
        ratio: values.ratio || '',
        cacheRatio: values.cacheRatio || '',
        createCacheRatio: values.createCacheRatio || '',
        completionRatio: values.completionRatio || '',
        imageRatio: values.imageRatio || '',
        audioRatio: values.audioRatio || '',
        audioCompletionRatio: values.audioCompletionRatio || '',
      }

      if (pricingMode === 'tiered_expr') {
        data.billingExpr = billingExpr
        data.requestRuleExpr = requestRuleExpr
      }

      if (pricingMode === 'wan') {
        data.wanConfig = serializeWanConfig(wanPrices)
        // 档价即每秒绝对单价，不依赖 ModelPrice/ModelRatio
        data.price = ''
        data.ratio = ''
      }

      if (pricingMode === 'happywan') {
        data.happyWanConfig = serializeHappyWanConfig(happyWanPrices)
        // 档价即输入/输出每秒绝对单价，不依赖 ModelPrice/ModelRatio
        data.price = ''
        data.ratio = ''
      }

      if (pricingMode === 'seedance') {
        data.seedanceConfig = serializeSeedanceConfig(seedancePrices)
        // 基准价（480p 不含视频）即 ModelRatio，后端据此换算档间倍率。
        data.ratio = seedancePrices['480p'].withoutVideo || ''
        data.price = ''
      }

      if (pricingMode === 'seedream') {
        data.seedreamConfig = serializeSeedreamConfig(seedreamPrices)
        data.price = ''
        data.ratio = ''
      }

      return data
    },
    [
      billingExpr,
      happyWanPrices,
      pricingMode,
      requestRuleExpr,
      seedancePrices,
      seedreamPrices,
      wanPrices,
    ]
  )

  useImperativeHandle(
    ref,
    () => ({
      commitDraft: async () => {
        const isValid = await form.trigger()
        if (!isValid || !validatePricingValues()) return null
        const data = buildSubmitData(form.getValues())
        // 改名（或新增）撞上已有模型名时拒绝提交，避免覆盖另一模型的定价。
        if (
          existingNames?.includes(data.name) &&
          data.name !== editData?.name
        ) {
          form.setError('name', {
            message: t('A model with this name already exists.'),
          })
          return null
        }
        return data
      },
    }),
    [form, validatePricingValues, buildSubmitData, existingNames, editData, t]
  )

  const showActions = Boolean(onSave)

  return (
    <div
      className={cn(
        'bg-background flex min-h-0 flex-1 flex-col overflow-hidden rounded-xl border',
        className
      )}
    >
      <div className='border-b p-4'>
        <div className='flex flex-wrap items-start justify-between gap-3'>
          <div className='min-w-0'>
            <h3 className='truncate text-base font-medium'>
              {isEditMode ? t('Edit model pricing') : t('Add model pricing')}
            </h3>
          </div>
        </div>
      </div>

      <Form {...form}>
        <form
          onSubmit={(event) => event.preventDefault()}
          className='flex min-h-0 flex-1 flex-col'
          autoComplete='off'
        >
          <div className='min-h-0 flex-1 overflow-y-auto p-4 pb-6'>
            <div className='grid items-start gap-4 xl:grid-cols-[minmax(0,1fr)_minmax(220px,260px)]'>
              <FieldGroup>
                {warnings.length > 0 && (
                  <Alert variant='destructive'>
                    <AlertTriangle data-icon='inline-start' />
                    <AlertDescription>
                      <div className='flex flex-col gap-1'>
                        {warnings.map((warning) => (
                          <span key={warning}>{warning}</span>
                        ))}
                      </div>
                    </AlertDescription>
                  </Alert>
                )}

                <FormField
                  control={form.control}
                  name='name'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Model name')}</FormLabel>
                      <FormControl>
                        <Input placeholder={t('gpt-4')} {...field} />
                      </FormControl>
                      <FormDescription>
                        {t(
                          'The exact model identifier as used in API requests.'
                        )}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <Tabs
                  value={pricingMode}
                  onValueChange={handleModeChange}
                  className='gap-4'
                >
                  <TabsList className='grid w-full grid-cols-7'>
                    <TabsTrigger value='per-token'>
                      {t('Per-token')}
                    </TabsTrigger>
                    <TabsTrigger value='per-request'>
                      {t('Per-request')}
                    </TabsTrigger>
                    <TabsTrigger value='tiered_expr'>
                      {t('Expression')}
                    </TabsTrigger>
                    <TabsTrigger value='wan'>{t('Wan')}</TabsTrigger>
                    <TabsTrigger value='happywan'>
                      {t('HappyWan')}
                    </TabsTrigger>
                    <TabsTrigger value='seedance'>{t('Seedance')}</TabsTrigger>
                    <TabsTrigger value='seedream'>{t('Seedream')}</TabsTrigger>
                  </TabsList>

                  <TabsContent value='per-token' className='pt-0'>
                    <FieldGroup className='gap-5'>
                      <Field>
                        <FieldLabel>{t('Input price')}</FieldLabel>
                        <PriceInput
                          value={promptPrice}
                          placeholder='3'
                          onChange={handlePromptPriceChange}
                        />
                        <FieldDescription>
                          {t('USD price per 1M input tokens.')}
                        </FieldDescription>
                      </Field>

                      <div className='grid gap-3 sm:grid-cols-[repeat(auto-fit,minmax(400px,1fr))]'>
                        {laneConfigs.map((lane) => {
                          const disabled =
                            lane.key === 'audioOutput' &&
                            (!laneEnabled.audioInput ||
                              !hasValue(lanePrices.audioInput))
                          return (
                            <PriceLane
                              key={lane.key}
                              title={t(lane.titleKey)}
                              description={t(lane.descriptionKey)}
                              placeholder={lane.placeholder}
                              value={lanePrices[lane.key]}
                              enabled={laneEnabled[lane.key]}
                              disabled={disabled}
                              onEnabledChange={(checked) =>
                                handleLaneToggle(lane.key, checked)
                              }
                              onChange={(value) =>
                                handleLanePriceChange(lane.key, value)
                              }
                            />
                          )
                        })}
                      </div>
                    </FieldGroup>
                  </TabsContent>

                  <TabsContent value='per-request' className='pt-0'>
                    <FieldGroup className='gap-5'>
                      <FormField
                        control={form.control}
                        name='price'
                        render={({ field }) => (
                          <FormItem className='contents'>
                            <Field>
                              <FieldLabel>{t('Fixed price')}</FieldLabel>
                              <FormControl>
                                <InputGroup>
                                  <InputGroupAddon>$</InputGroupAddon>
                                  <InputGroupInput
                                    inputMode='decimal'
                                    placeholder='0.01'
                                    {...field}
                                    onChange={(event) => {
                                      const value = event.target.value
                                      if (numericDraftRegex.test(value)) {
                                        field.onChange(value)
                                      }
                                    }}
                                  />
                                  <InputGroupAddon align='inline-end'>
                                    {t('per request')}
                                  </InputGroupAddon>
                                </InputGroup>
                              </FormControl>
                              <FieldDescription>
                                {t(
                                  'Cost in USD per request, regardless of tokens used.'
                                )}
                              </FieldDescription>
                              <FormMessage />
                            </Field>
                          </FormItem>
                        )}
                      />
                    </FieldGroup>
                  </TabsContent>

                  <TabsContent value='tiered_expr' className='pt-0'>
                    <FieldGroup className='gap-5'>
                      <TieredPricingEditor
                        key={editorReloadToken}
                        modelName={watchedValues.name}
                        billingExpr={billingExpr}
                        requestRuleExpr={requestRuleExpr}
                        onBillingExprChange={setBillingExpr}
                        onRequestRuleExprChange={setRequestRuleExpr}
                      />
                    </FieldGroup>
                  </TabsContent>

                  <TabsContent value='wan' className='pt-0'>
                    <FieldGroup className='gap-5'>
                      <Field>
                        <FieldLabel>
                          {t('Per-second resolution pricing')}
                        </FieldLabel>
                        <FieldDescription>
                          {t(
                            'Price per second of generated video for each resolution. Billing uses the actual video duration reported by the provider.'
                          )}
                        </FieldDescription>
                      </Field>
                      <div className='grid gap-3'>
                        {WAN_RESOLUTIONS.map((res) => (
                          <div
                            key={res}
                            className='grid gap-3 rounded-lg border p-3 sm:grid-cols-[64px_1fr] sm:items-center'
                          >
                            <span className='text-sm font-medium'>{res}</span>
                            <InputGroup>
                              <InputGroupAddon>$</InputGroupAddon>
                              <InputGroupInput
                                inputMode='decimal'
                                placeholder='0'
                                value={wanPrices[res]}
                                onChange={(event) =>
                                  handleWanPriceChange(res, event.target.value)
                                }
                              />
                              <InputGroupAddon align='inline-end'>
                                {t('per second')}
                              </InputGroupAddon>
                            </InputGroup>
                          </div>
                        ))}
                      </div>
                      <FieldDescription>
                        {t(
                          'Resolutions left empty will be rejected with a 400 for this model.'
                        )}
                      </FieldDescription>
                    </FieldGroup>
                  </TabsContent>

                  <TabsContent value='happywan' className='pt-0'>
                    <FieldGroup className='gap-5'>
                      <Field>
                        <FieldLabel>
                          {t('Per-second input/output resolution pricing')}
                        </FieldLabel>
                        <FieldDescription>
                          {t(
                            'Price per second for each resolution, split between the input (reference) video and the generated video. Billing uses the actual durations reported by the provider.'
                          )}
                        </FieldDescription>
                      </Field>
                      <div className='grid gap-3'>
                        {HAPPYWAN_RESOLUTIONS.map((res) => (
                          <div
                            key={res}
                            className='grid gap-3 rounded-lg border p-3 sm:grid-cols-[64px_1fr_1fr] sm:items-end'
                          >
                            <span className='text-sm font-medium'>{res}</span>
                            <Field>
                              <FieldLabel className='text-muted-foreground text-xs'>
                                {t('Input price')}
                              </FieldLabel>
                              <InputGroup>
                                <InputGroupAddon>$</InputGroupAddon>
                                <InputGroupInput
                                  inputMode='decimal'
                                  placeholder='0'
                                  value={happyWanPrices[res].input}
                                  onChange={(event) =>
                                    handleHappyWanPriceChange(
                                      res,
                                      'input',
                                      event.target.value
                                    )
                                  }
                                />
                                <InputGroupAddon align='inline-end'>
                                  {t('per second')}
                                </InputGroupAddon>
                              </InputGroup>
                            </Field>
                            <Field>
                              <FieldLabel className='text-muted-foreground text-xs'>
                                {t('Output price')}
                              </FieldLabel>
                              <InputGroup>
                                <InputGroupAddon>$</InputGroupAddon>
                                <InputGroupInput
                                  inputMode='decimal'
                                  placeholder='0'
                                  value={happyWanPrices[res].output}
                                  onChange={(event) =>
                                    handleHappyWanPriceChange(
                                      res,
                                      'output',
                                      event.target.value
                                    )
                                  }
                                />
                                <InputGroupAddon align='inline-end'>
                                  {t('per second')}
                                </InputGroupAddon>
                              </InputGroup>
                            </Field>
                          </div>
                        ))}
                      </div>
                      <FieldDescription>
                        {t(
                          'A resolution is enabled only when its output price is greater than 0. Leave the input price at 0 to bill the generated video only.'
                        )}
                      </FieldDescription>
                      <FieldDescription>
                        {t(
                          'Resolutions left empty will be rejected with a 400 for this model.'
                        )}
                      </FieldDescription>
                    </FieldGroup>
                  </TabsContent>

                  <TabsContent value='seedance' className='pt-0'>
                    <FieldGroup className='gap-5'>
                      <Field>
                        <FieldLabel>{t('Resolution pricing')}</FieldLabel>
                        <FieldDescription>
                          {t(
                            'Price per 1M tokens for each resolution, with and without video input. The 480p without-video price is the base ratio; other tiers are scaled relative to it.'
                          )}
                        </FieldDescription>
                      </Field>
                      <div className='grid gap-3'>
                        {SEEDANCE_RESOLUTIONS.map((res) => (
                          <div
                            key={res}
                            className='grid gap-3 rounded-lg border p-3 sm:grid-cols-[64px_1fr_1fr] sm:items-end'
                          >
                            <span className='text-sm font-medium'>{res}</span>
                            <Field>
                              <FieldLabel className='text-muted-foreground text-xs'>
                                {t('Without video input')}
                              </FieldLabel>
                              <PriceInput
                                value={seedancePrices[res].withoutVideo}
                                placeholder='0'
                                onChange={(value) =>
                                  handleSeedancePriceChange(
                                    res,
                                    'withoutVideo',
                                    value
                                  )
                                }
                              />
                            </Field>
                            <Field>
                              <FieldLabel className='text-muted-foreground text-xs'>
                                {t('With video input')}
                              </FieldLabel>
                              <PriceInput
                                value={seedancePrices[res].withVideo}
                                placeholder='0'
                                onChange={(value) =>
                                  handleSeedancePriceChange(
                                    res,
                                    'withVideo',
                                    value
                                  )
                                }
                              />
                            </Field>
                          </div>
                        ))}
                      </div>
                      <FieldDescription>
                        {t(
                          'Resolutions left empty will be rejected with a 400 for this model.'
                        )}
                      </FieldDescription>
                    </FieldGroup>
                  </TabsContent>

                  <TabsContent value='seedream' className='pt-0'>
                    <FieldGroup className='gap-5'>
                      <Field>
                        <FieldLabel>{t('Input image price')}</FieldLabel>
                        <InputGroup>
                          <InputGroupAddon>$</InputGroupAddon>
                          <InputGroupInput
                            inputMode='decimal'
                            placeholder='0.02'
                            value={seedreamPrices.inputImagePrice}
                            onChange={(event) =>
                              handleSeedreamPriceChange(
                                'inputImagePrice',
                                event.target.value
                              )
                            }
                          />
                          <InputGroupAddon align='inline-end'>
                            {t('per image')}
                          </InputGroupAddon>
                        </InputGroup>
                        <FieldDescription>
                          {t('Cost per input (reference) image.')}
                        </FieldDescription>
                      </Field>
                      <Field>
                        <FieldLabel>{t('Output image price')}</FieldLabel>
                        <InputGroup>
                          <InputGroupAddon>$</InputGroupAddon>
                          <InputGroupInput
                            inputMode='decimal'
                            placeholder='0.3'
                            value={seedreamPrices.outputImagePrice}
                            onChange={(event) =>
                              handleSeedreamPriceChange(
                                'outputImagePrice',
                                event.target.value
                              )
                            }
                          />
                          <InputGroupAddon align='inline-end'>
                            {t('per image')}
                          </InputGroupAddon>
                        </InputGroup>
                        <FieldDescription>
                          {t('Cost per generated image.')}
                        </FieldDescription>
                      </Field>
                    </FieldGroup>
                  </TabsContent>
                </Tabs>
              </FieldGroup>

              <aside className='bg-muted/20 sticky top-0 rounded-lg border'>
                <div className='border-b px-3 py-2'>
                  <div className='text-sm font-medium'>{t('Preview')}</div>
                </div>
                <div className='divide-y'>
                  {previewRows.map((row) => (
                    <div key={row.key} className='grid gap-1 px-3 py-2.5'>
                      <span className='text-muted-foreground text-xs'>
                        {row.label}
                      </span>
                      <span
                        className={cn(
                          'min-w-0 text-sm',
                          row.multiline
                            ? 'font-mono text-xs leading-5 break-words whitespace-pre-wrap'
                            : 'truncate'
                        )}
                      >
                        {row.value}
                      </span>
                    </div>
                  ))}
                </div>
              </aside>
            </div>
          </div>
          {showActions && (
            <div className='bg-background/95 supports-[backdrop-filter]:bg-background/80 shrink-0 border-t p-3 backdrop-blur'>
              <div className='flex flex-col-reverse gap-2 sm:flex-row sm:justify-end'>
                {onSave && (
                  <Button
                    type='button'
                    onClick={onSave}
                    disabled={isSaving}
                    className='w-full sm:w-auto'
                  >
                    <Save data-icon='inline-start' />
                    {isSaving ? t('Saving...') : t('Save model prices')}
                  </Button>
                )}
              </div>
            </div>
          )}
        </form>
      </Form>
    </div>
  )
})
