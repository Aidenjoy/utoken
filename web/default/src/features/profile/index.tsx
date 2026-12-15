import { useSearch } from '@tanstack/react-router'

import { Main } from '@/components/layout'
import {
  CardStaggerContainer,
  CardStaggerItem,
} from '@/components/page-transition'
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
import { AccountSecurity } from '@/features/auth/Account'
import { ClientApproval, ClientDevices } from '@/features/auth/ClientAccess'
import { useAuthStore } from '@/stores/auth-store'

import { AboutLicenseCard } from './components/about-license-card'
import { LanguagePreferencesCard } from './components/language-preferences-card'
import { ProfileHeader } from './components/profile-header'
import { ProfileSettingsCard } from './components/profile-settings-card'
import { useProfile } from './hooks'

export function Profile() {
  const { profile, loading, refreshProfile } = useProfile()
  const { desktop } = useSearch({ from: '/_authenticated/profile/' })
  const user = useAuthStore((s) => s.auth.user)

  return (
    <Main>
      <div className='min-h-0 flex-1 overflow-auto px-3 py-3 sm:px-4 sm:py-6'>
        <CardStaggerContainer className='mx-auto flex w-full max-w-3xl flex-col gap-4 sm:gap-6'>
          {desktop && user && (
            <CardStaggerItem>
              <ClientApproval request={desktop} username={user.username} />
            </CardStaggerItem>
          )}
          <CardStaggerItem>
            <ProfileHeader profile={profile} loading={loading} />
          </CardStaggerItem>

          <CardStaggerItem>
            <ProfileSettingsCard
              profile={profile}
              loading={loading}
              onProfileUpdate={refreshProfile}
            />
          </CardStaggerItem>

          <CardStaggerItem>
            <AccountSecurity />
          </CardStaggerItem>
          <CardStaggerItem>
            {user && <ClientDevices uid={user.id} />}
          </CardStaggerItem>
          <CardStaggerItem>
            <LanguagePreferencesCard
              profile={profile}
              onProfileUpdate={refreshProfile}
            />
          </CardStaggerItem>

          <CardStaggerItem>
            <AboutLicenseCard />
          </CardStaggerItem>
        </CardStaggerContainer>
      </div>
    </Main>
  )
}
