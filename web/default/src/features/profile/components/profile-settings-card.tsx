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
import { Loader2, UserPen } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { TitledCard } from '@/components/ui/titled-card'
import { useAuthStore } from '@/stores/auth-store'

import { useProfile } from '../hooks'
import type { UserProfile } from '../types'

// ============================================================================
// Profile Settings Card Component
// ============================================================================

interface ProfileSettingsCardProps {
  profile: UserProfile | null
  loading: boolean
  onProfileUpdate: () => void
}

export function ProfileSettingsCard({
  profile,
  loading,
  onProfileUpdate,
}: ProfileSettingsCardProps) {
  const { t } = useTranslation()
  const { auth } = useAuthStore()
  const { updateProfile, updating } = useProfile()
  const [displayName, setDisplayName] = useState('')

  useEffect(() => {
    setDisplayName(profile?.display_name ?? '')
  }, [profile?.display_name])

  const handleSave = async () => {
    const ok = await updateProfile({ display_name: displayName.trim() })
    if (ok && auth.user) {
      auth.setUser({ ...auth.user, display_name: displayName.trim() })
    }
    if (ok) onProfileUpdate()
  }

  return (
    <TitledCard
      title={t('Profile')}
      description={t('Your identity on this creative platform')}
      icon={<UserPen className='h-4 w-4' />}
      disableHoverEffect
    >
      {loading ? (
        <div className='space-y-4'>
          <Skeleton className='h-9 w-full' />
          <Skeleton className='h-9 w-full' />
        </div>
      ) : (
        <div className='space-y-4'>
          <div className='grid gap-2'>
            <Label htmlFor='profile-username'>{t('Username')}</Label>
            <Input
              id='profile-username'
              value={profile?.username ?? ''}
              disabled
            />
          </div>

          <div className='grid gap-2'>
            <Label htmlFor='profile-email'>{t('Email')}</Label>
            <Input id='profile-email' value={profile?.email ?? ''} disabled />
          </div>

          <div className='grid gap-2'>
            <Label htmlFor='profile-display-name'>{t('Display name')}</Label>
            <Input
              id='profile-display-name'
              value={displayName}
              maxLength={20}
              placeholder={t('Enter your display name')}
              onChange={(event) => setDisplayName(event.target.value)}
            />
            <p className='text-muted-foreground text-xs'>
              {t('Display name can be up to 20 characters.')}
            </p>
          </div>

          <Button onClick={handleSave} disabled={updating}>
            {updating && <Loader2 className='h-4 w-4 animate-spin' />}
            {t('Save')}
          </Button>
        </div>
      )}
    </TitledCard>
  )
}
