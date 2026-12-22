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
import { useWalletFundingSummary } from '../hooks/use-wallet-funding-summary'
import { WalletFundingView } from './wallet-funding-view'

interface WalletStatsCardProps {
  loading?: boolean
}

/** 本人钱包资金三分视图：数据来自 /api/user/self/wallet_summary。 */
export function WalletStatsCard(props: WalletStatsCardProps) {
  const { data, isLoading, isError, isFetching, refetch } =
    useWalletFundingSummary(!props.loading)

  return (
    <WalletFundingView
      summary={data}
      isLoading={props.loading || isLoading}
      isError={isError}
      isFetching={isFetching}
      onRetry={() => void refetch()}
    />
  )
}
