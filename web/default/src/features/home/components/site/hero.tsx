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

import { useAuthStore } from '@/stores/auth-store'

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
  const { auth } = useAuthStore()
  const workspaceTarget = auth.user ? '/director' : '/login'
  let hint = '正在读取你的系统类型'
  if (detected) {
    hint = `已识别你的系统：${TARGET_LABELS[detected]}`
  } else if (isSettled) {
    hint = '未识别到系统类型，可在下方选择对应安装包'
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
              {HERO.badge}
            </span>
          </Reveal>

          <Reveal from='up' delay={90}>
            <h1 className='yh-hero__title'>
              <span className='yh-hero__title-accent'>{HERO.titleLine}</span>
              <span>
                {HERO.titleAccent}
                <em className='yh-grad not-italic'>{HERO.titleGradient}</em>
              </span>
            </h1>
          </Reveal>

          <Reveal from='up' delay={170}>
            <p className='yh-hero__lead'>{HERO.lead}</p>
            <p className='yh-hero__body'>{HERO.body}</p>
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
                  下载客户端
                </a>
              ) : (
                <button
                  type='button'
                  className='yh-btn yh-btn--primary'
                  onClick={() => scrollToSection('downloads')}
                >
                  <DownloadIcon />
                  下载客户端
                </button>
              )}
              <Link to={workspaceTarget} className='yh-btn yh-btn--ghost'>
                <PlayIcon />
                进入工作台
              </Link>
            </div>
            <p
              className='yh-hero__body'
              style={{ marginTop: 14, fontSize: 12, opacity: 0.85 }}
            >
              {hint}
              {version ? ` · v${version}` : ''}
              {size ? ` · 安装包 ${size}` : ''}
            </p>
          </Reveal>
        </div>

        <Reveal from='right' delay={140} className='yh-hero__visual'>
          <div className='yh-hero__frame'>
            <img
              src={HERO.visual}
              alt='友画画布工作台：节点式生成图片与视频'
              width={591}
              height={338}
              fetchPriority='high'
              decoding='async'
            />
          </div>
        </Reveal>
      </div>
    </section>
  )
}
