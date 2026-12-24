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
import {
  ArrowRight,
  Cpu,
  Download,
  GitBranch,
  HardDrive,
  Play,
  ScanFace,
  X,
} from 'lucide-react'
import { useEffect, useState } from 'react'

import { CREATIVE_HOME } from '@/lib/app-mode'
import { useAuthStore } from '@/stores/auth-store'

import { useDetectedTarget } from './components/download/use-detected-target'
import { useDownloadConfig } from './components/download/use-download-config'
import { PlavoCanvasStage } from './components/plavo/plavo-canvas-stage'
import { PlavoSiteLayout } from './components/plavo/plavo-site-layout'
import { DownloadSection } from './components/site/download-section'
import {
  DEFAULT_CANVAS_PRESET,
  SHOWCASE_WORKS,
  type ShowcaseWorkItem,
} from './plavo-site-data'

export function Home() {
  const user = useAuthStore((s) => s.auth.user)
  const detected = useDetectedTarget()
  const { byKey, loading, error, reload } = useDownloadConfig()

  const [demoOpen, setDemoOpen] = useState(false)
  const [selectedWork, setSelectedWork] = useState<ShowcaseWorkItem | null>(
    null
  )

  const startTarget = user ? CREATIVE_HOME : '/sign-in'

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setDemoOpen(false)
        setSelectedWork(null)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])

  return (
    <PlavoSiteLayout>
      <meta
        property='og:title'
        content='PLAVO | 专业 AI 视频与无限画布工作流创作平台'
      />
      <meta property='og:image' content='/logo.png' />
      <meta
        property='og:description'
        content='剧本分镜、多模态视频生成、角色一致性控制与节点式工作流，全链路专业级 AI 影视创作平台。'
      />

      {/* 1. Hero 首屏 + 2D 空间无限画布工作台 */}
      <section className='plavo-hero'>
        <div className='plavo-container'>
          <div className='mb-4 inline-flex items-center gap-2 rounded-full border border-white/10 bg-white/[0.04] px-3.5 py-1 text-xs font-medium text-zinc-300'>
            <span
              className='size-1.5 rounded-full bg-[#00D2FF] shadow-[0_0_8px_#00D2FF]'
              aria-hidden='true'
            />
            <span>PLAVO · 专业 AI 视频与无限画布工作流创作平台</span>
          </div>

          <h1 className='plavo-hero__title'>
            无限画布，开启{' '}
            <span className='plavo-hero__title-accent'>AI 视频创作</span> 新纪元
          </h1>

          <p className='plavo-hero__sub'>
            剧本分镜 · 多模态视频生成 ·
            角色一致性控制与节点式工作流，全链路专业级 AI 影视创作平台
          </p>

          <div className='plavo-hero__actions'>
            <Link
              to={startTarget}
              className='plavo-btn plavo-btn--primary plavo-btn--lg'
            >
              免费进入画布工作台
              <ArrowRight className='size-4' />
            </Link>
            <button
              type='button'
              onClick={() => setDemoOpen(true)}
              className='plavo-btn plavo-btn--glass plavo-btn--lg'
            >
              <Play className='size-4 text-zinc-300' />
              观看平台演示
            </button>
          </div>

          <PlavoCanvasStage preset={DEFAULT_CANVAS_PRESET} />

          <p className='mt-3.5 text-[11px] font-medium tracking-widest text-zinc-500 uppercase'>
            无限画布节点工作流 · Infinite Canvas Node Workflow
          </p>
        </div>
      </section>

      {/* 2. 核心能力 Bento 非对称矩阵（12 列：7+5 / 5+7） */}
      <section className='plavo-section border-t border-white/[0.06]'>
        <div className='plavo-container'>
          <div className='mb-8 flex flex-col justify-between gap-3 sm:flex-row sm:items-end'>
            <div>
              <h2 className='text-xl font-bold text-white sm:text-2xl'>
                为专业 AI 影视管线而生
              </h2>
              <p className='mt-1 text-xs text-zinc-400 sm:text-sm'>
                从剧本拆镜到本地高速渲染，四大核心能力构建可控、可复用的工业化工作台
              </p>
            </div>
            <Link
              to='/workflow'
              className='inline-flex shrink-0 items-center gap-1 text-sm font-medium text-zinc-300 hover:text-white'
            >
              查看完整工作流导览
              <ArrowRight className='size-4' />
            </Link>
          </div>

          <div className='grid grid-cols-1 gap-4 lg:grid-cols-12'>
            {/* 宽卡 A（7 列）：节点式无限画布 */}
            <div className='plavo-card relative overflow-hidden p-6 lg:col-span-7'>
              <div className='flex items-center gap-2 text-xs font-medium text-zinc-400'>
                <GitBranch className='size-4 text-[#00D2FF]' />
                <span>NODE-BASED CANVAS</span>
              </div>
              <h3 className='mt-2.5 text-lg font-bold text-white'>
                节点式无限画布，非破坏性分支编排
              </h3>
              <p className='mt-1.5 max-w-xl text-sm leading-relaxed text-zinc-400'>
                把「剧本 → 分镜 → 首尾帧 →
                视频」全部铺展在二维空间中。任意节点随时局部重绘或拉出新分支，彻底告别线性聊天窗口的上下文混乱。
              </p>
              <div className='mt-5 flex flex-wrap items-center gap-2 text-xs'>
                {['剧本分镜', '角色锚定', '首尾帧生图', 'AI 视频合成'].map(
                  (step, idx) => (
                    <span
                      key={step}
                      className='inline-flex items-center gap-1.5 rounded-lg border border-white/10 bg-white/[0.04] px-3 py-1.5 text-zinc-200'
                    >
                      <span className='text-[10px] text-zinc-500'>
                        0{idx + 1}
                      </span>
                      {step}
                    </span>
                  )
                )}
              </div>
            </div>

            {/* 方卡 B（5 列）：多模型统一引擎 */}
            <div className='plavo-card p-6 lg:col-span-5'>
              <div className='flex items-center gap-2 text-xs font-medium text-zinc-400'>
                <Cpu className='size-4 text-[#60A5FA]' />
                <span>MULTI-MODAL ENGINE</span>
              </div>
              <h3 className='mt-2.5 text-lg font-bold text-white'>
                多模型统一调度引擎
              </h3>
              <p className='mt-1.5 text-sm leading-relaxed text-zinc-400'>
                一个画布串联文本、生图与视频模型，按镜头需求自由切换档位与原生配音。
              </p>
              <div className='mt-5 grid grid-cols-2 gap-2 text-xs'>
                {[
                  '文本导演拆镜',
                  '4K 高清生图',
                  '首尾帧双约束',
                  '音画同步视频',
                ].map((cap) => (
                  <div
                    key={cap}
                    className='rounded-lg border border-white/[0.08] bg-white/[0.03] px-3 py-2 text-zinc-300'
                  >
                    {cap}
                  </div>
                ))}
              </div>
            </div>

            {/* 方卡 C（5 列）：角色与场景跨镜头锁定 */}
            <div className='plavo-card p-6 lg:col-span-5'>
              <div className='flex items-center gap-2 text-xs font-medium text-zinc-400'>
                <ScanFace className='size-4 text-[#00D2FF]' />
                <span>IDENTITY CONSISTENCY</span>
              </div>
              <h3 className='mt-2.5 text-lg font-bold text-white'>
                角色与场景跨镜头锁定
              </h3>
              <p className='mt-1.5 text-sm leading-relaxed text-zinc-400'>
                通过角色三视图与场景圣经锚定，确保主角在远景、中景、特写中保持五官与服装一致。
              </p>
              <div className='mt-5 space-y-2 text-xs'>
                <div className='flex items-center justify-between text-zinc-400'>
                  <span>主角色身份一致权重</span>
                  <span className='font-semibold text-white'>92%</span>
                </div>
                <div className='h-1.5 w-full overflow-hidden rounded-full bg-white/10'>
                  <div className='h-full w-[92%] rounded-full bg-gradient-to-r from-[#004BFF] to-[#00D2FF]' />
                </div>
              </div>
            </div>

            {/* 宽卡 D（7 列）：原生桌面端高速工作台 */}
            <div className='plavo-card flex flex-col justify-between p-6 lg:col-span-7'>
              <div>
                <div className='flex items-center gap-2 text-xs font-medium text-zinc-400'>
                  <HardDrive className='size-4 text-[#60A5FA]' />
                  <span>LOCAL-FIRST DESKTOP STUDIO</span>
                </div>
                <h3 className='mt-2.5 text-lg font-bold text-white'>
                  原生桌面端高速工作台 · 大素材零上传卡顿
                </h3>
                <p className='mt-1.5 max-w-xl text-sm leading-relaxed text-zinc-400'>
                  Windows 与 macOS 原生客户端，本地 SQLite
                  工程库与内置媒体运行时，4K
                  素材即点即看，支持跨设备工程导入导出与一键更新。
                </p>
              </div>
              <div className='mt-5 flex flex-wrap items-center gap-3'>
                <a
                  href='/#download'
                  className='plavo-btn plavo-btn--glass plavo-btn--sm'
                >
                  <Download className='size-3.5' />
                  下载 Windows / macOS 客户端
                </a>
                <span className='text-xs text-zinc-500'>
                  支持 Win x64 · Apple Silicon · Intel Mac
                </span>
              </div>
            </div>
          </div>
        </div>
      </section>

      {/* 3. 全出血影院海报画廊（16:9 暗调电影质感） */}
      <section className='plavo-section border-t border-white/[0.06]'>
        <div className='plavo-container'>
          <div className='mb-7 flex items-end justify-between gap-4'>
            <div>
              <h2 className='text-xl font-bold text-white sm:text-2xl'>
                创作工作流画廊
              </h2>
              <p className='mt-1 text-xs text-zinc-400 sm:text-sm'>
                点击海报查看对应节点工作流链路，一键进入工作台复现
              </p>
            </div>
            <Link
              to='/workflow'
              className='inline-flex shrink-0 items-center gap-1 text-sm font-medium text-zinc-300 hover:text-white'
            >
              探索全部能力
              <ArrowRight className='size-4' />
            </Link>
          </div>

          <div className='grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4'>
            {SHOWCASE_WORKS.map((work) => (
              <button
                key={work.id}
                type='button'
                onClick={() => setSelectedWork(work)}
                className='group relative aspect-[16/9] w-full overflow-hidden rounded-2xl border border-white/[0.08] bg-[#101218] text-left transition hover:border-white/25'
              >
                <img
                  src={work.coverImage}
                  alt={work.title}
                  loading='lazy'
                  className='h-full w-full object-cover transition-transform duration-500 group-hover:scale-105'
                />
                <div
                  className='absolute inset-0'
                  style={{
                    background:
                      'linear-gradient(180deg, transparent 30%, rgba(7, 8, 12, 0.92) 100%)',
                  }}
                />
                <div className='absolute top-2.5 right-2.5 rounded-md bg-black/65 px-2 py-0.5 text-[10px] font-medium text-zinc-200 backdrop-blur'>
                  {work.duration}
                </div>
                <div className='absolute inset-x-0 bottom-0 flex items-end justify-between gap-2 p-4'>
                  <div className='min-w-0'>
                    <div className='text-[11px] font-medium text-zinc-300'>
                      {work.categoryLabel}
                    </div>
                    <div className='mt-0.5 truncate text-sm font-bold text-white'>
                      {work.title}
                    </div>
                  </div>
                  <span className='flex size-8 shrink-0 items-center justify-center rounded-full border border-white/20 bg-white/10 text-white backdrop-blur transition group-hover:border-[#004BFF] group-hover:bg-[#004BFF]'>
                    <Play className='size-3.5 fill-current' />
                  </span>
                </div>
              </button>
            ))}
          </div>
        </div>
      </section>

      {/* 4. 桌面客户端下载区（中性暗黑 + 仅推荐卡蓝主按钮） */}
      <div id='download' className='border-t border-white/[0.06]'>
        <DownloadSection
          byKey={byKey}
          loading={loading}
          error={error}
          reload={reload}
          detected={detected}
        />
      </div>

      {/* 平台演示弹窗 */}
      {demoOpen ? (
        <div
          className='plavo-modal-backdrop'
          role='dialog'
          aria-modal='true'
          aria-label='PLAVO 平台工作流演示'
          onClick={() => setDemoOpen(false)}
        >
          <div className='plavo-modal' onClick={(e) => e.stopPropagation()}>
            <div className='flex items-center justify-between gap-4'>
              <h3 className='text-lg font-bold text-white'>
                PLAVO 无限画布工作流演示
              </h3>
              <button
                type='button'
                onClick={() => setDemoOpen(false)}
                aria-label='关闭弹窗'
                className='rounded-lg p-1.5 text-zinc-400 hover:bg-white/10 hover:text-white'
              >
                <X className='size-5' />
              </button>
            </div>
            <p className='mt-2 text-sm text-zinc-400'>
              从剧本分镜、角色锚定、首尾帧生图到 AI 视频合成，全链路可视化编排：
            </p>
            <div className='mt-4 space-y-2'>
              {DEFAULT_CANVAS_PRESET.nodes.map((node, idx) => (
                <div
                  key={node.id}
                  className='rounded-xl border border-white/[0.08] bg-[#151821] p-3.5'
                >
                  <div className='flex items-center justify-between'>
                    <span className='text-sm font-semibold text-white'>
                      0{idx + 1}. {node.title}
                    </span>
                    <span className='text-xs text-zinc-400'>{node.tag}</span>
                  </div>
                  <p className='mt-1 text-xs text-zinc-400'>{node.meta}</p>
                </div>
              ))}
            </div>
            <div className='mt-5 flex flex-wrap justify-end gap-3'>
              <Link
                to='/workflow'
                onClick={() => setDemoOpen(false)}
                className='plavo-btn plavo-btn--glass plavo-btn--sm'
              >
                浏览完整工作流导览
              </Link>
              <Link
                to={startTarget}
                onClick={() => setDemoOpen(false)}
                className='plavo-btn plavo-btn--primary plavo-btn--sm'
              >
                立即进入工作台
                <ArrowRight className='size-3.5' />
              </Link>
            </div>
          </div>
        </div>
      ) : null}

      {/* 工作流案例详情弹窗 */}
      {selectedWork ? (
        <div
          className='plavo-modal-backdrop'
          role='dialog'
          aria-modal='true'
          aria-label={selectedWork.title}
          onClick={() => setSelectedWork(null)}
        >
          <div className='plavo-modal' onClick={(e) => e.stopPropagation()}>
            <div className='flex items-start justify-between gap-4'>
              <div>
                <span className='inline-block rounded-full border border-white/10 bg-white/[0.06] px-2.5 py-0.5 text-xs font-medium text-zinc-200'>
                  {selectedWork.categoryLabel}
                </span>
                <h3 className='mt-2 text-xl font-bold text-white'>
                  {selectedWork.title}
                </h3>
              </div>
              <button
                type='button'
                onClick={() => setSelectedWork(null)}
                aria-label='关闭弹窗'
                className='rounded-lg p-1.5 text-zinc-400 hover:bg-white/10 hover:text-white'
              >
                <X className='size-5' />
              </button>
            </div>
            <p className='mt-3 text-sm text-zinc-300'>
              {selectedWork.workflowSummary}
            </p>
            <div className='mt-4 flex flex-wrap gap-2'>
              {selectedWork.nodes.map((step) => (
                <span
                  key={step}
                  className='rounded-lg border border-white/10 bg-[#151821] px-2.5 py-1 text-xs text-zinc-200'
                >
                  {step}
                </span>
              ))}
            </div>
            <div className='mt-6 flex flex-wrap items-center justify-end gap-3 border-t border-white/[0.08] pt-4'>
              <a
                href='/#download'
                onClick={() => setSelectedWork(null)}
                className='plavo-btn plavo-btn--glass plavo-btn--sm'
              >
                <Download className='size-3.5' />
                下载客户端
              </a>
              <Link
                to={startTarget}
                onClick={() => setSelectedWork(null)}
                className='plavo-btn plavo-btn--primary plavo-btn--sm'
              >
                进入工作台创作
                <ArrowRight className='size-3.5' />
              </Link>
            </div>
          </div>
        </div>
      ) : null}
    </PlavoSiteLayout>
  )
}
