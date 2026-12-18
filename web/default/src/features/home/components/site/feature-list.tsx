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

import { cn } from '@/lib/utils'

import { FEATURES } from './content'
import { CheckIcon } from './icons'
import { Reveal } from './reveal'

/**
 * 五个功能区块。
 *
 * 文案、列表与图标均为 HTML 结构，配图使用素材包中的独立分区 WebP，
 * 不使用整张设计稿作为背景。
 */
export function FeatureList() {
  const { t } = useTranslation()
  return (
    <div className='yh-container'>
      <div className='yh-features'>
        {FEATURES.map((feature, index) => (
          <section
            key={feature.id}
            id={feature.id}
            className={cn(
              'yh-feature',
              index % 2 === 1 && 'yh-feature--tinted'
            )}
            aria-labelledby={`${feature.id}-title`}
          >
            <Reveal from='left' className='yh-feature__text'>
              <span className='yh-feature__icon'>
                <feature.Icon />
              </span>
              <h2 id={`${feature.id}-title`} className='yh-feature__title'>
                {t(feature.title)}
              </h2>
              <p className='yh-feature__desc'>{t(feature.description)}</p>
              <ul className='yh-feature__list'>
                {feature.bullets.map((bullet) => (
                  <li key={bullet} className='yh-feature__item'>
                    <CheckIcon />
                    {t(bullet)}
                  </li>
                ))}
              </ul>
            </Reveal>

            <Reveal from='right' delay={110} className='yh-feature__visual'>
              <img
                src={feature.image}
                alt={t(feature.alt)}
                width={feature.width}
                height={feature.height}
                loading='lazy'
                decoding='async'
                className='yh-shot'
              />
            </Reveal>
          </section>
        ))}
      </div>
    </div>
  )
}
