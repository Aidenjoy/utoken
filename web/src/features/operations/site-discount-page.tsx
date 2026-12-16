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

import { SectionPageLayout } from '@/components/layout'

import { PublicDiscountSection } from '../system-settings/billing/public-discount-section'
import { SettingsPageProvider } from '../system-settings/components/settings-page-context'
import {
  getOptionValue,
  useSystemOptions,
} from '../system-settings/hooks/use-system-options'

const optionDefaults = { 'billing_setting.public_discount': 1 }

export function SiteDiscountPage() {
  const { t } = useTranslation()
  const { data, isLoading } = useSystemOptions()
  const [actionsContainer, setActionsContainer] =
    useState<HTMLDivElement | null>(null)

  const legacyDiscount = getOptionValue(data?.data, optionDefaults)[
    'billing_setting.public_discount'
  ]

  return (
    <SettingsPageProvider actionsContainer={actionsContainer}>
      <SectionPageLayout>
        <SectionPageLayout.Title>{t('Site Discount')}</SectionPageLayout.Title>
        <SectionPageLayout.Actions>
          <div
            ref={setActionsContainer}
            className='flex flex-wrap items-center justify-end gap-2'
          />
        </SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          {isLoading ? (
            <div className='text-muted-foreground flex min-h-40 items-center justify-center text-sm'>
              {t('Loading settings...')}
            </div>
          ) : (
            <PublicDiscountSection legacyDiscount={legacyDiscount} />
          )}
        </SectionPageLayout.Content>
      </SectionPageLayout>
    </SettingsPageProvider>
  )
}
