import { useTranslation } from 'react-i18next'

import {
  useAvailableModels,
  type ModelOption,
} from '@/features/model-services/use-available-models'
import { useBillingCatalog } from '@/features/model-services/use-billing-catalog'

// Keep the selected user model first. A platform choice always requires an explicit quote.
export function useWorkbenchModels() {
  const { t } = useTranslation()
  const { options } = useAvailableModels('image')
  const { data } = useBillingCatalog()
  const extra: ModelOption[] = (data?.Offers ?? [])
    .filter((x) => x.Business === 'workbench')
    .map((x) => ({
      value: `points:${x.Code}:${x.Spec}`,
      label: [t('Billing points'), x.Model, x.Spec, x.Points, x.Code].join(
        ' · '
      ),
      model: x.Model,
      serviceId: 0,
      serviceName: t('Billing points'),
      categorySource: 'manual',
    }))
  return {
    // Catalog responses can arrive first. Never select a points offer on the user's behalf.
    legacyDefault: options[0]?.value ?? '',
    options: extra.length
      ? [
          ...options.map((x) => ({
            ...x,
            label: `${t('Billing legacy')} · ${x.label}`,
          })),
          ...extra,
        ]
      : options,
  }
}
