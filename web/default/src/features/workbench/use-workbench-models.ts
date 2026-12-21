import { useTranslation } from 'react-i18next'

import {
  useAvailableModels,
  type ModelOption,
} from '@/features/model-services/use-available-models'
import { useBillingCatalog } from '@/features/model-services/use-billing-catalog'

// 渠道只使用当前目录，避免重新显示缓存中的旧服务报价。
export function useWorkbenchModels() {
  const { t } = useTranslation()
  const { options, legacyModels } = useAvailableModels('image')
  const { data } = useBillingCatalog(legacyModels)
  const legacyDefault = options[0]?.value ?? ''
  if (!legacyModels) return { legacyDefault, options }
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
    legacyDefault,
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
