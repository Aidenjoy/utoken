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
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { OwnerFilter } from '@/components/owner-filter'
import { WalletFundingView } from '@/features/wallet/components/wallet-funding-view'
import type { OwnerSelection } from '@/lib/owner'
import { useAuthStore } from '@/stores/auth-store'

import { getOperationsWalletFunding } from './api'

// 资金看板：与个人钱包同一套三行视图，默认看全部用户合计，可切到指定用户。
export function FundingDashboard() {
  const { t } = useTranslation()
  const [owner, setOwner] = useState<OwnerSelection>({ kind: 'all' })
  const selfId = useAuthStore((s) => s.auth.user?.id)
  let userId: number | undefined
  if (owner.kind === 'user') {
    userId = owner.id
  } else if (owner.kind === 'self') {
    userId = selfId
  }

  // 不保留上一份数据：换人时先回到骨架屏，避免把别人的数字挂在新选中的人名下。
  const { data, isPending, isError, isFetching, refetch } = useQuery({
    queryKey: ['operations-wallet-funding', userId ?? 'all'],
    queryFn: async () => {
      const result = await getOperationsWalletFunding(userId)
      if (!result.success || !result.data) {
        throw new Error(result.message || 'Failed to load wallet funding')
      }
      return result.data
    },
    staleTime: 30 * 1000,
  })

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        {t('Funding Dashboard')}
      </SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        <OwnerFilter value={owner} onChange={setOwner} />
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <div className='mx-auto w-full max-w-7xl'>
          <WalletFundingView
            summary={data}
            isLoading={isPending}
            isError={isError}
            isFetching={isFetching}
            onRetry={() => void refetch()}
          />
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
