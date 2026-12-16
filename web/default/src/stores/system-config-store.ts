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
import { create } from 'zustand'
import { persist } from 'zustand/middleware'

import { DEFAULT_SYSTEM_NAME, DEFAULT_LOGO } from '@/lib/constants'

export type CurrencyDisplayType = 'USD' | 'CNY' | 'TOKENS' | 'CUSTOM'

export interface CurrencyConfig {
  /** Whether to render quota values as currency instead of raw units */
  displayInCurrency: boolean
  /** Currency presentation strategy configured by the admin */
  quotaDisplayType: CurrencyDisplayType
  /**
   * Divisor that turns a stored amount into USD. Backend amounts are stored in
   * micro quota, so this is `QuotaPerUnit * MICRO_PER_QUOTA` (5e11 by default).
   */
  quotaPerUnit: number
  /** Exchange rate from USD to the configured local currency */
  usdExchangeRate: number
  /** Custom currency symbol configured by the admin (used when type === CUSTOM) */
  customCurrencySymbol: string
  /** Exchange rate from USD to the custom currency (used when type === CUSTOM) */
  customCurrencyExchangeRate: number
}

/** Stored amounts are micro quota: 1 quota = MICRO_PER_QUOTA micro. */
export const MICRO_PER_QUOTA = 1_000_000

/** Admin option value (quota per USD); keeps the ratio / per-call price semantics. */
export const DEFAULT_QUOTA_PER_UNIT_OPTION = 500_000

export interface SystemConfig {
  systemName: string
  logo: string
  footerHtml?: string
  demoSiteEnabled?: boolean
  displayTokenStatEnabled?: boolean
  currency: CurrencyConfig
}

export const DEFAULT_CURRENCY_CONFIG: CurrencyConfig = {
  displayInCurrency: true,
  quotaDisplayType: 'USD',
  quotaPerUnit: DEFAULT_QUOTA_PER_UNIT_OPTION * MICRO_PER_QUOTA,
  usdExchangeRate: 1,
  customCurrencySymbol: '¤',
  customCurrencyExchangeRate: 1,
}

interface SystemConfigState {
  config: SystemConfig
  loading: boolean
  loadedLogoUrl: string
  setConfig: (config: Partial<SystemConfig>) => void
  setLoadedLogoUrl: (url: string) => void
  setLoading: (loading: boolean) => void
}

/** v1 stored the quota-unit divisor (500000); v2 stores the micro divisor. */
const CURRENCY_STORAGE_VERSION = 2

/**
 * v1 persisted configs carry the pre-micro divisor, which would render every
 * amount 1e6 times too large until `/api/status` overwrites it. Only quota-unit
 * values are rescaled; an already-micro divisor (>= MICRO_PER_QUOTA) is kept.
 */
function migratePersistedCurrency(persisted: unknown, version: number): unknown {
  if (version >= CURRENCY_STORAGE_VERSION || typeof persisted !== 'object') {
    return persisted
  }
  if (persisted === null) return persisted

  const state = persisted as { config?: SystemConfig }
  const currency = state.config?.currency
  if (
    !currency ||
    typeof currency.quotaPerUnit !== 'number' ||
    currency.quotaPerUnit <= 0 ||
    currency.quotaPerUnit >= MICRO_PER_QUOTA
  ) {
    return persisted
  }

  return {
    ...state,
    config: {
      ...state.config,
      currency: {
        ...currency,
        quotaPerUnit: currency.quotaPerUnit * MICRO_PER_QUOTA,
      },
    },
  }
}

/**
 * System configuration store with automatic persistence
 * Manages system name, logo, footer HTML and loading states
 */
export const useSystemConfigStore = create<SystemConfigState>()(
  persist(
    (set) => ({
      config: {
        systemName: DEFAULT_SYSTEM_NAME,
        logo: DEFAULT_LOGO,
        currency: { ...DEFAULT_CURRENCY_CONFIG },
      },
      loading: true,
      loadedLogoUrl: DEFAULT_LOGO,
      setConfig: (newConfig) =>
        set((state) => ({
          config: {
            ...state.config,
            ...newConfig,
            currency: {
              ...state.config.currency,
              ...(newConfig.currency ?? {}),
            },
          },
        })),
      setLoadedLogoUrl: (url) => set({ loadedLogoUrl: url }),
      setLoading: (loading) => set({ loading }),
    }),
    {
      name: 'system-config-storage',
      version: CURRENCY_STORAGE_VERSION,
      migrate: migratePersistedCurrency,
      partialize: (state) => ({
        config: state.config,
        loadedLogoUrl: state.loadedLogoUrl,
      }),
    }
  )
)

// Selector helpers for convenience
export const getSystemName = () =>
  useSystemConfigStore.getState().config.systemName

export const getLogo = () => useSystemConfigStore.getState().config.logo

export const getFooterHtml = () =>
  useSystemConfigStore.getState().config.footerHtml
