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

import { useSystemConfigStore } from '@/stores/system-config-store'

import { useDetectedTarget } from './components/download/use-detected-target'
import { useDownloadConfig } from './components/download/use-download-config'
import { DownloadSection } from './components/site/download-section'
import { FeatureList } from './components/site/feature-list'
import { Hero } from './components/site/hero'
import { SiteFooter } from './components/site/site-footer'
import { SiteHeader } from './components/site/site-header'

import './components/site/long-page.css'

export function Home() {
  const { t } = useTranslation()
  const { systemName, logo } = useSystemConfigStore((s) => s.config)
  const detected = useDetectedTarget()
  const { byKey, isSettled } = useDownloadConfig()
  const entry = detected ? byKey[detected] : undefined

  return (
    <div className='yh-site'>
      <meta property='og:title' content={systemName} />
      <meta property='og:image' content={logo} />
      <meta property='og:description' content={t('Multimodal AI canvas')} />
      <SiteHeader />
      <main>
        <Hero
          detected={detected}
          isSettled={isSettled}
          version={entry?.version}
          size={entry?.size}
          downloadUrl={entry?.url}
        />
        <FeatureList />
        <DownloadSection
          byKey={byKey}
          isSettled={isSettled}
          detected={detected}
        />
      </main>
      <SiteFooter />
    </div>
  )
}
