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
import { ArrowRight, CheckCircle2, Cpu, Download, Layers } from 'lucide-react'
import { useState } from 'react'

import { CREATIVE_HOME } from '@/lib/app-mode'
import { useAuthStore } from '@/stores/auth-store'

import { PlavoCanvasStage } from './components/plavo/plavo-canvas-stage'
import { PlavoSiteLayout } from './components/plavo/plavo-site-layout'
import {
  WORKFLOW_CAPABILITY_CARDS,
  WORKFLOW_TOUR_ITEMS,
} from './plavo-site-data'

export function WorkflowTourPage() {
  const user = useAuthStore((s) => s.auth.user)
  const startTarget = user ? CREATIVE_HOME : '/sign-in'
  const [activeId, setActiveId] = useState(WORKFLOW_TOUR_ITEMS[0].id)

  const current =
    WORKFLOW_TOUR_ITEMS.find((item) => item.id === activeId) ??
    WORKFLOW_TOUR_ITEMS[0]

  return (
    <PlavoSiteLayout>
      <section className='plavo-hero'>
        <div className='plavo-container'>
          <span className='inline-flex items-center gap-1.5 rounded-full border border-white/10 bg-white/[0.04] px-3.5 py-1 text-xs font-medium text-zinc-300'>
            <Layers className='size-3.5 text-[#00D2FF]' />
            Infinite Canvas & Node-Based Workflow
          </span>
          <h1 className='plavo-hero__title mt-4'>无限画布与节点式工作流</h1>
          <p className='plavo-hero__sub'>
            可视化编排剧本分镜、角色设定、多模态生图与视频生成节点，打造专业级
            AI 影视工业化管线
          </p>
        </div>
      </section>

      {/* 交互工作流导览区：左侧 5 项差异化切换 + 右侧 3 节点聚焦视窗（零裁切） */}
      <section className='pb-16'>
        <div className='plavo-container'>
          <div className='grid grid-cols-1 gap-6 lg:grid-cols-12'>
            <div className='flex flex-col gap-2.5 lg:col-span-4'>
              {WORKFLOW_TOUR_ITEMS.map((item, idx) => {
                const active = item.id === current.id
                return (
                  <button
                    key={item.id}
                    type='button'
                    onClick={() => setActiveId(item.id)}
                    className={`rounded-2xl border p-4 text-left transition-all ${
                      active
                        ? 'border-[#004BFF]/70 bg-[#151821] shadow-[0_8px_24px_-12px_rgba(0,75,255,0.45)]'
                        : 'border-white/[0.08] bg-[#101218] hover:border-white/20'
                    }`}
                  >
                    <span
                      className={`text-xs font-semibold ${
                        active ? 'text-[#38BDF8]' : 'text-zinc-500'
                      }`}
                    >
                      0{idx + 1} · {item.enTitle}
                    </span>
                    <div className='mt-1 text-base font-semibold text-white'>
                      {item.title}
                    </div>
                    <p className='mt-1 text-xs text-zinc-400'>{item.tagline}</p>
                  </button>
                )
              })}
            </div>

            <div className='flex flex-col gap-4 lg:col-span-8'>
              <PlavoCanvasStage
                key={current.id}
                preset={current.preset}
                compact
              />

              <div className='plavo-card p-5'>
                <p className='text-sm leading-relaxed text-zinc-300'>
                  {current.description}
                </p>
                <ul className='mt-4 grid grid-cols-1 gap-2 sm:grid-cols-3'>
                  {current.highlights.map((h) => (
                    <li
                      key={h}
                      className='flex items-start gap-2 text-xs text-zinc-200'
                    >
                      <CheckCircle2 className='mt-0.5 size-3.5 shrink-0 text-[#00D2FF]' />
                      <span>{h}</span>
                    </li>
                  ))}
                </ul>
                <div className='mt-5 flex flex-wrap items-center justify-between gap-3 border-t border-white/[0.08] pt-4'>
                  <div className='flex flex-wrap gap-2.5'>
                    {current.metrics.map((m) => (
                      <span
                        key={m.label}
                        className='rounded-lg border border-white/[0.08] bg-[#151821] px-3 py-1.5 text-xs text-zinc-300'
                      >
                        {m.label}：
                        <strong className='text-white'>{m.value}</strong>
                      </span>
                    ))}
                  </div>
                  <Link
                    to={startTarget}
                    className='plavo-btn plavo-btn--primary plavo-btn--sm'
                  >
                    立即体验该工作流
                    <ArrowRight className='size-3.5' />
                  </Link>
                </div>
              </div>
            </div>
          </div>
        </div>
      </section>

      {/* 工作流能力矩阵 */}
      <section className='plavo-section border-t border-white/[0.06]'>
        <div className='plavo-container'>
          <div className='mb-8 text-center'>
            <h2 className='text-2xl font-bold text-white'>
              全栈多模态工作流能力矩阵
            </h2>
            <p className='mt-2 text-sm text-zinc-400'>
              云端与桌面客户端无缝衔接，满足从个人短片到团队制片的全部生产需求
            </p>
          </div>

          <div className='grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4'>
            {WORKFLOW_CAPABILITY_CARDS.map((card) => (
              <div
                key={card.id}
                className='plavo-card flex flex-col justify-between p-5'
              >
                <div>
                  <div className='flex items-center justify-between'>
                    <Cpu className='size-5 text-zinc-300' />
                    <span className='rounded-full border border-white/10 bg-white/[0.05] px-2.5 py-0.5 text-[11px] text-zinc-300'>
                      {card.tag}
                    </span>
                  </div>
                  <h3 className='mt-3 text-base font-bold text-white'>
                    {card.title}
                  </h3>
                  <div className='text-xs text-zinc-500'>{card.enTitle}</div>
                  <p className='mt-2 text-xs leading-relaxed text-zinc-400'>
                    {card.description}
                  </p>
                </div>
                <div className='mt-5 flex items-center gap-3'>
                  <Link
                    to={startTarget}
                    className='inline-flex items-center gap-1 text-xs font-semibold text-[#60A5FA] hover:underline'
                  >
                    立即体验
                    <ArrowRight className='size-3.5' />
                  </Link>
                  <a
                    href='/#download'
                    className='inline-flex items-center gap-1 text-xs text-zinc-400 hover:text-white'
                  >
                    <Download className='size-3.5' />
                    桌面端
                  </a>
                </div>
              </div>
            ))}
          </div>
        </div>
      </section>
    </PlavoSiteLayout>
  )
}
