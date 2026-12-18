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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CheckSquare, RefreshCcw } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ErrorState } from '@/components/error-state'
import { Button } from '@/components/ui/button'
import { ButtonGroup } from '@/components/ui/button-group'
import {
  buildPricingChanges,
  getModelPricing,
  saveModelPricing,
  invalidateModelPricing,
  type ModelPricingConfig,
  type ModelPricingChange,
} from '@/features/model-pricing/api'
import {
  getSitePricingCurrency,
  isValidPricingCurrency,
} from '@/features/model-pricing/currency'
import { applyPriceSyncSelections } from '@/features/model-pricing/pricing'
import { handleServerError } from '@/lib/handle-server-error'
import {
  requireServerSuccess,
  createServerError,
} from '@/lib/server-error-message'
import { useSystemConfigStore } from '@/stores/system-config-store'

import {
  fetchUpstreamRatios,
  getSystemOptions,
  getUpstreamChannels,
  updateSystemOption,
} from '../api'
import type {
  DifferencesMap,
  PricingSyncModels,
  PricingSyncValues,
  UpstreamChannel,
  UpstreamConfig,
} from '../types'
import { safeJsonParse } from '../utils/json-parser'
import { ChannelSelectorDialog } from './channel-selector-dialog'
import {
  ConflictConfirmDialog,
  type ConflictItem,
} from './conflict-confirm-dialog'
import {
  DEFAULT_ENDPOINT,
  MODELS_DEV_PRESET_ENDPOINT,
  MODELS_DEV_PRESET_ID,
  OFFICIAL_CHANNEL_ENDPOINT,
  OFFICIAL_CHANNEL_ID,
  OPENROUTER_CHANNEL_TYPE,
  OPENROUTER_ENDPOINT,
} from './constants'
import { PriceAdjustmentSelect } from './price-adjustment-select'
import {
  adjustSyncPrice,
  type PriceAdjustment,
} from './upstream-price-adjustment'
import {
  describeSyncPrice,
  getSyncExpressionPricing,
  getUpstreamDisplayName,
  type PricingSourceSelection,
} from './upstream-ratio-sync-helpers'
import { UpstreamRatioSyncTable } from './upstream-ratio-sync-table'
import {
  parseSyncConfigOptionMap,
  SYNC_CONFIG_FIELDS,
  SYNC_CONFIG_OPTION_KEYS,
} from './upstream-sync-config'

function getDefaultEndpointForChannel(channel: UpstreamChannel): string {
  if (channel.id === MODELS_DEV_PRESET_ID) return MODELS_DEV_PRESET_ENDPOINT
  if (channel.id === OFFICIAL_CHANNEL_ID) return OFFICIAL_CHANNEL_ENDPOINT
  if (channel.type === OPENROUTER_CHANNEL_TYPE) return OPENROUTER_ENDPOINT
  return DEFAULT_ENDPOINT
}

// wan / seedance / seedream tier tables are stored in system options instead of
// the model-pricing payload, so they are saved per option key.
type SyncConfigUpdate = {
  key: string
  entries: Array<{ model: string; value: string }>
}

// The billing engine picks the tier table by mode, so a model priced by one of
// these modes stops charging from its table the moment its mode is rewritten.
const TIER_BILLING_MODES = ['wan', 'seedance', 'seedream']

type SyncPreview = {
  conflicts: ConflictItem[]
  changes: ModelPricingChange[]
  configUpdates: SyncConfigUpdate[]
  resolutions: Record<string, PricingSyncValues>
  exchangeRateSummary?: string
}

function collectSyncConfigUpdates(
  resolutions: Record<string, PricingSyncValues>
): SyncConfigUpdate[] {
  return SYNC_CONFIG_FIELDS.flatMap((field): SyncConfigUpdate[] => {
    const entries = Object.entries(resolutions).flatMap(([model, values]) => {
      const value = values[field]
      return typeof value === 'string' && value.trim() ? [{ model, value }] : []
    })
    if (!entries.length) return []
    return [{ key: SYNC_CONFIG_OPTION_KEYS[field], entries }]
  })
}

// Merge the selected models into the stored map and keep every other model:
// this page only ever writes the values it compared.
async function saveSyncConfigOptions(
  updates: SyncConfigUpdate[],
  invalidMessage: string
) {
  if (!updates.length) return
  const options = requireServerSuccess(await getSystemOptions()).data
  for (const update of updates) {
    const stored = options.find((option) => option.key === update.key)?.value
    const map = parseSyncConfigOptionMap(stored)
    if (!map) throw new Error(invalidMessage)
    let changed = false
    for (const entry of update.entries) {
      if (map[entry.model] === entry.value) continue
      map[entry.model] = entry.value
      changed = true
    }
    if (!changed) continue
    await requireServerSuccess(
      await updateSystemOption({ key: update.key, value: JSON.stringify(map) })
    )
  }
}

export function UpstreamRatioSync() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const currencyConfig = useSystemConfigStore((state) => state.config.currency)
  const currency = useMemo(
    () => getSitePricingCurrency(currencyConfig),
    [currencyConfig]
  )
  const rate = isValidPricingCurrency(currency) ? currency.exchangeRate : null
  const [pricingBaseline, setPricingBaseline] =
    useState<ModelPricingConfig | null>(null)
  const [channelDialogOpen, setChannelDialogOpen] = useState(false)
  const [conflictDialogOpen, setConflictDialogOpen] = useState(false)
  const [selectedChannelIds, setSelectedChannelIds] = useState<number[]>([])
  const [channelEndpoints, setChannelEndpoints] = useState<
    Record<number, string>
  >({})
  const [differences, setDifferences] = useState<DifferencesMap>({})
  const [prices, setPrices] = useState<PricingSyncModels>({})
  const [selections, setSelections] = useState<
    Record<string, { source: string; adjustment: PriceAdjustment }>
  >({})
  const selectedSources = useMemo(
    () =>
      Object.fromEntries(
        Object.entries(selections).map(([model, entry]) => [
          model,
          entry.source,
        ])
      ),
    [selections]
  )
  const adjustments = useMemo(
    () =>
      Object.fromEntries(
        Object.entries(selections).map(([model, entry]) => [
          model,
          entry.adjustment,
        ])
      ),
    [selections]
  )
  const [preview, setPreview] = useState<SyncPreview | null>(null)
  const [loadingBaseline, setLoadingBaseline] = useState(false)
  const { data: channelsData } = useQuery({
    queryKey: ['upstream-channels'],
    queryFn: async () => requireServerSuccess(await getUpstreamChannels()),
    enabled: channelDialogOpen,
  })
  const channels = useMemo(() => channelsData?.data ?? [], [channelsData?.data])
  useEffect(() => {
    if (!channels.length) return
    setChannelEndpoints((previous) => {
      const next = { ...previous }
      for (const channel of channels) {
        next[channel.id] ??= getDefaultEndpointForChannel(channel)
      }
      return next
    })
  }, [channels])
  const adjustedPrices = useMemo(
    () =>
      Object.fromEntries(
        Object.entries(selections).map(([model, entry]) => [
          model,
          adjustSyncPrice(
            prices[model]?.upstreams[entry.source] ?? {},
            entry.adjustment,
            rate
          ),
        ])
      ),
    [selections, prices, rate]
  )
  const hasAdjustmentErrors = Object.values(adjustedPrices).some(
    (result) => result.error
  )
  const adjustedCount = Object.values(selections).filter(
    (entry) => entry.adjustment !== 'keep'
  ).length
  const fetchMutation = useMutation({
    mutationFn: async (request: Parameters<typeof fetchUpstreamRatios>[0]) => {
      const response = await fetchUpstreamRatios(request)
      if (!response.success || !response.data?.prices) {
        throw createServerError(response, t('Failed to fetch upstream prices'))
      }
      const results = response.data.test_results
      if (
        results.length &&
        results.every((result) => result.status === 'error')
      ) {
        throw new Error(
          results
            .map(
              (result) =>
                `${getUpstreamDisplayName(result.name, t)}: ${result.error}`
            )
            .join(', ')
        )
      }
      return response
    },
    onMutate: () => {
      setPrices({})
      setDifferences({})
      setSelections({})
    },
    onSuccess: (response) => {
      const errors = response.data.test_results.filter(
        (result) => result.status === 'error'
      )
      if (errors.length) {
        toast.warning(
          t('Some channels failed: {{errorMsg}}', {
            errorMsg: errors
              .map(
                (result) =>
                  `${getUpstreamDisplayName(result.name, t)}: ${result.error}`
              )
              .join(', '),
          })
        )
      }
      setDifferences(response.data.differences)
      setPrices(response.data.prices)
      if (!Object.keys(response.data.prices).length) {
        toast.success(t('No price differences found'))
      }
    },
    onError: (error: Error) =>
      handleServerError(error, t('Failed to fetch upstream prices')),
  })
  const syncMutation = useMutation({
    mutationFn: async (confirmed: SyncPreview) => {
      await saveModelPricing(confirmed.changes)
      await saveSyncConfigOptions(
        confirmed.configUpdates,
        t('Pricing must be a JSON object')
      )
      return confirmed.resolutions
    },
    onSuccess: async (saved) => {
      setPrices((previous) =>
        Object.fromEntries(
          Object.entries(previous).map(([name, row]) => [
            name,
            { ...row, current: saved[name] ?? row.current },
          ])
        )
      )
      setSelections({})
      setConflictDialogOpen(false)
      setPricingBaseline(null)
      toast.success(t('Prices synced successfully'))
      await invalidateModelPricing(queryClient)
      try {
        setPricingBaseline(await getModelPricing())
      } catch (error) {
        handleServerError(error, t('Reload pricing'))
      }
    },
    onError: (error: Error) =>
      handleServerError(error, t('Failed to sync prices')),
  })
  const handleConfirmChannelSelection = async (selectedIds: number[]) => {
    const selected = channels.filter((channel) =>
      selectedIds.includes(channel.id)
    )
    if (!selected.length) {
      toast.warning(t('Please select at least one channel'))
      return
    }
    const upstreams: UpstreamConfig[] = selected.map((channel) => ({
      id: channel.id,
      name: channel.name,
      base_url: channel.base_url,
      endpoint:
        channelEndpoints[channel.id] || getDefaultEndpointForChannel(channel),
    }))
    setLoadingBaseline(true)
    setPrices({})
    setDifferences({})
    fetchMutation.reset()
    setPricingBaseline(null)
    setSelections({})
    syncMutation.reset()
    try {
      setPricingBaseline(await getModelPricing())
      fetchMutation.mutate({ upstreams, timeout: 10, include_unchanged: true })
    } catch (error) {
      handleServerError(error, t('Failed to load model pricing'))
    } finally {
      setLoadingBaseline(false)
    }
  }
  const handleSelectPrices = useCallback(
    (selected: PricingSourceSelection[]) => {
      setSelections((previous) => {
        const next = { ...previous }
        for (const entry of selected) {
          if (!prices[entry.model]?.upstreams[entry.source]) continue
          if (next[entry.model]?.source === entry.source) continue
          next[entry.model] = { source: entry.source, adjustment: 'keep' }
        }
        return next
      })
    },
    [prices]
  )
  const handleUnselectPrices = useCallback((models: string[]) => {
    setSelections((previous) => {
      const next = { ...previous }
      for (const model of models) delete next[model]
      return next
    })
  }, [])
  const handleAdjustPrices = useCallback(
    (models: string[], adjustment: PriceAdjustment) => {
      setSelections((previous) => {
        const next = { ...previous }
        for (const model of models) {
          if (next[model]) next[model] = { ...next[model], adjustment }
        }
        return next
      })
    },
    []
  )
  const handleApplySync = () => {
    if (!pricingBaseline || hasAdjustmentErrors) return
    const resolutions: Record<string, PricingSyncValues> = {}
    const conflicts: ConflictItem[] = []
    // Upstream data normalizes every non-tiered_expr mode to ratio, so writing it
    // back would switch a locally tiered model to ratio billing. Such a model
    // syncs its prices and tier tables while keeping its own billing mode.
    const storedModes = safeJsonParse<Record<string, unknown>>(
      pricingBaseline.options['billing_setting.billing_mode'],
      { fallback: {}, silent: true }
    )
    const keptModes = new Map<string, string>()
    for (const [model, entry] of Object.entries(selections)) {
      const selected = adjustedPrices[model]?.values
      const row = prices[model]
      if (!row || !selected) return
      resolutions[model] = selected
      const localMode = storedModes?.[model]
      if (
        typeof localMode === 'string' &&
        TIER_BILLING_MODES.includes(localMode)
      ) {
        keptModes.set(model, localMode)
      }
      let adjustment = t('Keep source price')
      if (entry.adjustment === 'divide') {
        adjustment = t('Divide by exchange rate (÷ {{rate}})', {
          rate: String(rate),
        })
      }
      if (entry.adjustment === 'multiply') {
        adjustment = t('Multiply by exchange rate (× {{rate}})', {
          rate: String(rate),
        })
      }
      conflicts.push({
        model,
        channel: getUpstreamDisplayName(entry.source, t),
        current: describeSyncPrice(row.current, t),
        newVal: describeSyncPrice(selected, t),
        adjustment,
        note: keptModes.has(model)
          ? t(
              'Local {{mode}} billing is kept; sync does not switch this model to ratio billing.',
              { mode: localMode }
            )
          : undefined,
        siteVal:
          isValidPricingCurrency(currency) &&
          (selected.billing_mode !== 'tiered_expr' ||
            getSyncExpressionPricing(String(selected.billing_expr), t))
            ? describeSyncPrice(selected, t, currency)
            : undefined,
      })
    }
    try {
      const after = applyPriceSyncSelections(
        pricingBaseline.options,
        resolutions
      )
      if (keptModes.size) {
        const modes = JSON.parse(
          after['billing_setting.billing_mode'] || '{}'
        ) as Record<string, string>
        for (const [model, mode] of keptModes) modes[model] = mode
        after['billing_setting.billing_mode'] = JSON.stringify(modes)
      }
      // Freeze the exact save payload and its preview together. Changes to the
      // site exchange rate while this dialog is open cannot change the charge.
      setPreview({
        conflicts,
        resolutions,
        configUpdates: collectSyncConfigUpdates(resolutions),
        changes: buildPricingChanges(
          pricingBaseline,
          pricingBaseline.options,
          after
        ),
        exchangeRateSummary: isValidPricingCurrency(currency)
          ? t('Current exchange rate: 1 USD = {{rate}} {{currency}}', {
              rate: String(rate),
              currency: currency.label,
            })
          : undefined,
      })
      syncMutation.reset()
      setConflictDialogOpen(true)
    } catch (error) {
      handleServerError(error, t('Failed to sync prices'))
    }
  }
  const isLoading =
    loadingBaseline || fetchMutation.isPending || syncMutation.isPending
  const selectedModels = Object.keys(selections)
  const batchAdjustmentDisabled =
    isLoading || selectedModels.length === 0 || rate === null
  return (
    <div className='flex h-full min-h-0 flex-col gap-3'>
      <div className='flex shrink-0 flex-wrap items-center gap-2'>
        <PriceAdjustmentSelect
          value={null}
          currency={currency}
          label={t('Set selected prices')}
          disabled={isLoading || !Object.keys(selections).length}
          onChange={(mode) => handleAdjustPrices(Object.keys(selections), mode)}
        />
        <span className='text-muted-foreground text-xs'>
          {isValidPricingCurrency(currency)
            ? t('Current exchange rate: 1 USD = {{rate}} {{currency}}', {
                rate: String(rate),
                currency: currency.label,
              })
            : t('A valid site exchange rate is required.')}
        </span>
      </div>
      <div className='min-h-0 flex-1'>
        {fetchMutation.isError ? (
          <ErrorState
            description={fetchMutation.error.message}
            action={
              <Button
                variant='outline'
                onClick={() =>
                  void handleConfirmChannelSelection(selectedChannelIds)
                }
              >
                {t('Retry')}
              </Button>
            }
          />
        ) : (
          <UpstreamRatioSyncTable
            toolbar={
              <Button
                variant='outline'
                onClick={() => setChannelDialogOpen(true)}
                disabled={isLoading}
              >
                <RefreshCcw className='size-4' aria-hidden />
                {t('Select price sources')}
              </Button>
            }
            prices={prices}
            differences={differences}
            selectedSources={selectedSources}
            adjustments={adjustments}
            adjustedPrices={adjustedPrices}
            currency={currency}
            onAdjustPrices={handleAdjustPrices}
            isDisabled={isLoading}
            isSyncing={fetchMutation.isPending || loadingBaseline}
            onSelectPrices={handleSelectPrices}
            onUnselectPrices={handleUnselectPrices}
          />
        )}
      </div>
      <div className='flex shrink-0 flex-wrap items-center justify-between gap-2 border-t pt-3'>
        <div className='flex flex-wrap items-center gap-2'>
          <span className='text-muted-foreground text-sm' role='status'>
            {t('{{count}} selected models', {
              count: Object.keys(selectedSources).length,
            })}
          </span>
          {adjustedCount > 0 && (
            <span className='text-muted-foreground text-sm'>
              {t('Exchange rate adjustments: {{count}}', {
                count: adjustedCount,
              })}
            </span>
          )}
          <ButtonGroup aria-label={t('Set selected prices')}>
            <Button
              type='button'
              variant='outline'
              size='sm'
              className='tabular-nums'
              disabled={batchAdjustmentDisabled}
              aria-label={t('Multiply by exchange rate (× {{rate}})', {
                rate: String(rate ?? '—'),
              })}
              title={t('Multiply by exchange rate (× {{rate}})', {
                rate: String(rate ?? '—'),
              })}
              onClick={() => handleAdjustPrices(selectedModels, 'multiply')}
            >
              × {rate ?? '—'}
            </Button>
            <Button
              type='button'
              variant='outline'
              size='sm'
              className='tabular-nums'
              disabled={batchAdjustmentDisabled}
              aria-label={t('Divide by exchange rate (÷ {{rate}})', {
                rate: String(rate ?? '—'),
              })}
              title={t('Divide by exchange rate (÷ {{rate}})', {
                rate: String(rate ?? '—'),
              })}
              onClick={() => handleAdjustPrices(selectedModels, 'divide')}
            >
              ÷ {rate ?? '—'}
            </Button>
          </ButtonGroup>
          {Object.keys(selectedSources).length > 0 && (
            <Button
              variant='ghost'
              size='sm'
              disabled={isLoading}
              onClick={() => setSelections({})}
            >
              {t('Clear selection')}
            </Button>
          )}
        </div>
        <Button
          onClick={handleApplySync}
          disabled={
            !pricingBaseline ||
            !Object.keys(selectedSources).length ||
            hasAdjustmentErrors ||
            isLoading
          }
        >
          <CheckSquare className='size-4' aria-hidden />
          {t('Apply Sync')}
        </Button>
      </div>
      <ChannelSelectorDialog
        open={channelDialogOpen}
        onOpenChange={setChannelDialogOpen}
        channels={channels}
        selectedChannelIds={selectedChannelIds}
        onSelectedChannelIdsChange={setSelectedChannelIds}
        channelEndpoints={channelEndpoints}
        onChannelEndpointsChange={setChannelEndpoints}
        onConfirm={handleConfirmChannelSelection}
      />
      <ConflictConfirmDialog
        open={conflictDialogOpen}
        onOpenChange={(open) => {
          if (!syncMutation.isPending) setConflictDialogOpen(open)
        }}
        conflicts={preview?.conflicts ?? []}
        exchangeRateSummary={preview?.exchangeRateSummary}
        onConfirm={() => {
          if (preview) syncMutation.mutate(preview)
        }}
        isLoading={syncMutation.isPending}
        error={syncMutation.error?.message}
        onReload={() => {
          setConflictDialogOpen(false)
          setSelections({})
          setPrices({})
          setDifferences({})
          setPricingBaseline(null)
          syncMutation.reset()
          setChannelDialogOpen(true)
        }}
      />
    </div>
  )
}
