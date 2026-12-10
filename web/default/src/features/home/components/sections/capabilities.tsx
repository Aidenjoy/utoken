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

import capModels from '@/assets/home/cap-models-1280.webp'

import { Ecosystem } from './ecosystem'

// 眉标与标签复用导航/功能已有键，配图独立生成。
const lines = [
  {
    eyebrow: 'Model Square',
    title: 'One key, every model',
    desc: 'Dozens of model providers route through one unified API and one bill',
    chips: ['Unified API', 'One bill', 'Auto routing'],
    img: capModels,
  },
]

/**
 * Below-the-fold capability grid. Each entry carries its own generated still,
 * eyebrow, copy and feature chips, so the dark cinematic world set by the hero
 * keeps its visual weight all the way down the page.
 */
export function Capabilities() {
  const { t } = useTranslation()

  return (
    <section
      className='home-section home-caps'
      aria-labelledby='home-caps-title'
    >
      <div className='home-caps-inner'>
        <div className='home-caps-head'>
          <h2 id='home-caps-title' className='home-heading'>
            {t('AI API Gateway Platform')}
          </h2>
          <p className='home-muted home-caps-sub'>
            {t(
              'Automatic failover, load balancing, and rate limiting across providers. Route to the best model for every request.'
            )}
          </p>
        </div>
        <div className='home-caps-grid'>
          {lines.map((line) => (
            <article key={line.eyebrow} className='home-cap-card'>
              <p className='home-cap-eyebrow'>{t(line.eyebrow)}</p>
              <h3 className='home-cap-card-title'>{t(line.title)}</h3>
              <p className='home-cap-card-desc'>{t(line.desc)}</p>
              <ul className='home-cap-chips'>
                {line.chips.map((chip) => (
                  <li key={chip}>{t(chip)}</li>
                ))}
              </ul>
              <div className='home-cap-card-media'>
                <img src={line.img} alt='' loading='lazy' decoding='async' />
              </div>
            </article>
          ))}
        </div>
      </div>
      <Ecosystem />
    </section>
  )
}
