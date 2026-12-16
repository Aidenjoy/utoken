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

import { SectionPageLayout } from '@/components/layout'

import { DiscountTemplatesDialogs } from './components/discount-templates-dialogs'
import { DiscountTemplatesPrimaryButtons } from './components/discount-templates-primary-buttons'
import { DiscountTemplatesProvider } from './components/discount-templates-provider'
import { DiscountTemplatesTable } from './components/discount-templates-table'

export function DiscountTemplates() {
  const { t } = useTranslation()
  return (
    <DiscountTemplatesProvider>
      <SectionPageLayout fixedContent>
        <SectionPageLayout.Title>
          {t('Discount Templates')}
        </SectionPageLayout.Title>
        <SectionPageLayout.Actions>
          <DiscountTemplatesPrimaryButtons />
        </SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          <DiscountTemplatesTable />
        </SectionPageLayout.Content>
      </SectionPageLayout>

      <DiscountTemplatesDialogs />
    </DiscountTemplatesProvider>
  )
}
