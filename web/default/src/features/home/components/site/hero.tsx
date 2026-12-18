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
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { CREATIVE_HOME } from '@/lib/app-mode'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { DOWNLOAD_TARGETS, type DownloadTargetKey } from '../download/platforms'
import { HERO } from './content'
import { DownloadIcon, PlayIcon, SparkIcon } from './icons'
import { scrollToSection } from './navigation'
import { Reveal } from './reveal'

type HeroProps = {
  /** 访客系统识别结果，用于下载按钮文案与提示 */
  detected: DownloadTargetKey | null
  /** 下载配置是否读取结束 */
  isSettled: boolean
  /** 识别平台对应的安装包信息 */
  version?: string
  size?: string
  downloadUrl?: string
}

const TARGET_LABELS = DOWNLOAD_TARGETS.reduce<Record<string, string>>(
  (labels, target) => {
    labels[target.key] = target.title
    return labels
  },
  {}
)

/** 首屏主视觉：文案 + 双入口 + 画布截图。 */
export function Hero(props: HeroProps) {
  const { detected, isSettled, version, size, downloadUrl } = props
  const { t } = useTranslation()
  const { systemName, logo } = useSystemConfigStore((s) => s.config)
  let hint = t('Detecting your operating system')
  if (detected) {
    hint = t('Detected system: {{platform}}', {
      platform: t(TARGET_LABELS[detected]),
    })
  } else if (isSettled) {
    hint = t('System not detected. Choose an installer below.')
  }

  return (
    <section id='top' className='yh-hero'>
      <div className='yh-hero__bg' aria-hidden='true' />
      <div className='yh-hero__grid' aria-hidden='true' />
      <span
        className='yh-orb'
        aria-hidden='true'
        style={{
          right: '6%',
          top: '8%',
          width: 260,
          height: 260,
          background:
            'radial-gradient(circle, rgba(150,116,255,.85), rgba(150,116,255,0) 70%)',
        }}
      />
      <span
        className='yh-orb'
        aria-hidden='true'
        style={{
          right: '32%',
          bottom: '-6%',
          width: 200,
          height: 200,
          animationDelay: '-6s',
          background:
            'radial-gradient(circle, rgba(255,138,60,.6), rgba(255,138,60,0) 70%)',
        }}
      />

      <div className='yh-container yh-hero__grid-layout'>
        <div className='yh-hero__text'>
          <Reveal from='up'>
            <span className='yh-badge'>
              <SparkIcon />
              {t(HERO.badge)}
            </span>
          </Reveal>

          <Reveal from='up' delay={90}>
            <h1 className='yh-hero__title'>
              <span className='yh-hero__title-accent'>{systemName}</span>
              <span>
                {t(HERO.titleAccent)}{' '}
                <em className='yh-grad not-italic'>{t(HERO.titleGradient)}</em>
              </span>
            </h1>
          </Reveal>

          <Reveal from='up' delay={170}>
            <p className='yh-hero__lead'>{t(HERO.lead)}</p>
            <p className='yh-hero__body'>{t(HERO.body)}</p>
          </Reveal>

          <Reveal from='up' delay={250}>
            <div className='yh-hero__actions'>
              {downloadUrl ? (
                <a
                  href={downloadUrl}
                  download
                  rel='noopener noreferrer'
                  className='yh-btn yh-btn--primary'
                >
                  <DownloadIcon />
                  {t('Download desktop app')}
                </a>
              ) : (
                <button
                  type='button'
                  className='yh-btn yh-btn--primary'
                  onClick={() => scrollToSection('downloads')}
                >
                  <DownloadIcon />
                  {t('Download desktop app')}
                </button>
              )}
              <Link to={CREATIVE_HOME} className='yh-btn yh-btn--ghost'>
                <PlayIcon />
                {t('Enter workspace')}
              </Link>
            </div>
            <p
              className='yh-hero__body'
              style={{ marginTop: 14, fontSize: 12, opacity: 0.85 }}
            >
              {hint}
              {version ? ` · v${version}` : ''}
              {size ? ` · ${t('Installer size {{size}}', { size })}` : ''}
            </p>
          </Reveal>
        </div>

        <Reveal from='right' delay={140} className='yh-hero__visual'>
          <div className='yh-hero__frame'>
            <img
              src={HERO.visual}
              alt={t(
                '{{name}} canvas with nodes for generating images and video',
                { name: systemName }
              )}
              width={591}
              height={338}
              fetchPriority='high'
              decoding='async'
            />
            <span className='yh-hero__brand' aria-hidden='true'>
              <img src={logo} alt='' />
              <span>{systemName}</span>
            </span>
          </div>
        </Reveal>
      </div>
    </section>
  )
}
