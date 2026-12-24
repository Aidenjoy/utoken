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
import {
  Film,
  Image as ImageIcon,
  Layers,
  MousePointer2,
  Play,
  Sliders,
  Sparkles,
  Type,
  ZoomIn,
} from 'lucide-react'
import { useState } from 'react'

import {
  DEFAULT_CANVAS_PRESET,
  type CanvasStagePreset,
} from '../../plavo-site-data'

export function PlavoCanvasStage({
  preset = DEFAULT_CANVAS_PRESET,
  compact = false,
}: {
  preset?: CanvasStagePreset
  /** 窄列（如 /workflow 右侧）使用 3 节点宽松聚焦排布，杜绝标题截断与正文重叠 */
  compact?: boolean
}) {
  const [selectedId, setSelectedId] = useState(
    preset.nodes.at(-1)?.id ?? preset.nodes[0].id
  )
  const activeNode =
    preset.nodes.find((n) => n.id === selectedId) ?? preset.nodes[0]

  return (
    <div className='plavo-window'>
      {/* 桌面工作台顶栏（中性深灰） */}
      <div className='plavo-window__bar'>
        <div className='flex min-w-0 items-center gap-3'>
          <div className='plavo-window__dots' aria-hidden='true'>
            <span />
            <span />
            <span />
          </div>
          <span className='truncate text-xs font-semibold text-zinc-100'>
            PLAVO Studio · {preset.projectTitle}
          </span>
        </div>
        <div className='hidden items-center gap-2 text-xs sm:flex'>
          <span className='rounded-md border border-white/10 bg-white/5 px-2 py-0.5 text-zinc-300'>
            {preset.statusBadge}
          </span>
          <span className='rounded-md border border-white/10 bg-white/5 px-2 py-0.5 text-zinc-400'>
            100%
          </span>
          <span className='inline-flex items-center gap-1 rounded-md bg-[#004BFF] px-2.5 py-0.5 font-medium text-white'>
            <Play className='size-3 fill-current' />
            运行
          </span>
        </div>
      </div>

      {/* 主体：左侧工具轨 + 右侧 2D 空间无限画布 */}
      <div className='flex'>
        <div
          className='hidden w-11 shrink-0 flex-col items-center gap-3 border-r border-white/[0.07] bg-[#0e1016] py-4 text-zinc-500 md:flex'
          aria-hidden='true'
        >
          <span className='flex size-7 items-center justify-center rounded-lg bg-white/10 text-white'>
            <MousePointer2 className='size-4' />
          </span>
          <Type className='size-4' />
          <ImageIcon className='size-4' />
          <Film className='size-4' />
          <Layers className='size-4' />
          <Sliders className='size-4' />
          <ZoomIn className='mt-auto size-4' />
        </div>

        <div className='plavo-window__grid min-w-0 flex-1'>
          {/* 桌面端 2D 空间画布 */}
          {compact ? (
            /* 窄容器聚焦 3 节点横向拓扑：文字 100% 完整可读，零裁切 */
            <div className='relative hidden rounded-xl border border-white/[0.07] bg-[#090b10] p-4 md:block'>
              <div className='grid grid-cols-3 gap-4'>
                {preset.nodes.slice(0, 3).map((node, i) => {
                  const isSelected = node.id === activeNode.id
                  return (
                    <button
                      key={node.id}
                      type='button'
                      onClick={() => setSelectedId(node.id)}
                      className={`relative flex flex-col rounded-xl border p-3 text-left transition-all ${
                        isSelected
                          ? 'border-[#00D2FF]/80 bg-[#151924] shadow-[0_0_24px_rgba(0,75,255,0.22)]'
                          : 'border-white/[0.09] bg-[#111319] hover:border-white/20'
                      }`}
                    >
                      <div className='flex items-center justify-between gap-2'>
                        <span className='text-[10px] font-semibold text-zinc-400'>
                          0{i + 1} · {node.tag}
                        </span>
                        <span
                          className='size-2 rounded-full'
                          style={{
                            backgroundColor: isSelected ? '#00D2FF' : '#52525b',
                          }}
                        />
                      </div>
                      <div className='mt-1.5 text-sm font-semibold text-zinc-100'>
                        {node.title}
                      </div>
                      {node.image ? (
                        <div className='relative mt-2.5 aspect-[16/10] w-full overflow-hidden rounded-lg border border-white/10 bg-black'>
                          <img
                            src={node.image}
                            alt={node.title}
                            loading='lazy'
                            className='h-full w-full object-cover'
                          />
                        </div>
                      ) : null}
                      {node.snippet ? (
                        <p className='mt-2.5 rounded-lg bg-black/40 p-2.5 text-xs leading-relaxed text-zinc-300'>
                          {node.snippet}
                        </p>
                      ) : null}
                      <div className='mt-auto pt-2.5 text-[11px] text-zinc-400'>
                        {node.meta}
                      </div>
                    </button>
                  )
                })}
              </div>
            </div>
          ) : (
            /* 首页宽容器 2D 自由空间拓扑（5 节点 + SVG 贝塞尔连线） */
            <div className='relative hidden h-[440px] w-full overflow-hidden rounded-xl border border-white/[0.07] bg-[#090b10] md:block'>
              <svg
                viewBox='0 0 1000 500'
                preserveAspectRatio='none'
                className='pointer-events-none absolute inset-0 h-full w-full'
                aria-hidden='true'
              >
                <defs>
                  <linearGradient
                    id='plavo-edge-glow'
                    x1='0%'
                    y1='0%'
                    x2='100%'
                    y2='0%'
                  >
                    <stop offset='0%' stopColor='#004BFF' />
                    <stop offset='60%' stopColor='#00D2FF' />
                    <stop offset='100%' stopColor='#60A5FA' />
                  </linearGradient>
                </defs>
                {preset.edges.map((edge) => (
                  <path
                    key={`${edge.from}-${edge.to}`}
                    d={edge.d}
                    fill='none'
                    stroke={
                      edge.highlight
                        ? 'url(#plavo-edge-glow)'
                        : 'rgba(255, 255, 255, 0.16)'
                    }
                    strokeWidth={edge.highlight ? 2.4 : 1.5}
                    strokeDasharray={edge.highlight ? undefined : '5 5'}
                  />
                ))}
              </svg>

              {preset.nodes.map((node) => {
                const isSelected = node.id === activeNode.id
                return (
                  <button
                    key={node.id}
                    type='button'
                    onClick={() => setSelectedId(node.id)}
                    style={{
                      left: `${node.x}%`,
                      top: `${node.y}%`,
                      width: `${node.width}%`,
                    }}
                    className={`absolute rounded-xl border p-2.5 text-left transition-all ${
                      isSelected
                        ? 'z-20 border-[#00D2FF]/85 bg-[#151924] shadow-[0_0_26px_rgba(0,75,255,0.28)]'
                        : 'z-10 border-white/[0.09] bg-[#111319]/95 hover:border-white/25'
                    }`}
                  >
                    <span
                      className='absolute top-1/2 -left-1.5 size-2.5 -translate-y-1/2 rounded-full border border-[#090b10] bg-[#00D2FF]'
                      aria-hidden='true'
                    />
                    <span
                      className='absolute top-1/2 -right-1.5 size-2.5 -translate-y-1/2 rounded-full border border-[#090b10] bg-[#2563EB]'
                      aria-hidden='true'
                    />

                    <div className='flex items-center justify-between gap-1.5'>
                      <span className='truncate text-xs font-semibold text-zinc-100'>
                        {node.title}
                      </span>
                      <span className='shrink-0 rounded bg-white/[0.07] px-1.5 py-0.5 text-[9px] font-semibold text-zinc-300'>
                        {node.tag}
                      </span>
                    </div>

                    {node.image ? (
                      <div className='relative mt-2 aspect-[16/10] w-full overflow-hidden rounded-lg border border-white/10 bg-black'>
                        <img
                          src={node.image}
                          alt={node.title}
                          loading='lazy'
                          className='h-full w-full object-cover'
                        />
                        {node.kind === 'video' ? (
                          <span className='absolute inset-0 flex items-center justify-center bg-black/25'>
                            <span className='flex size-8 items-center justify-center rounded-full bg-[#004BFF] text-white shadow-lg'>
                              <Play className='size-3.5 fill-current' />
                            </span>
                          </span>
                        ) : null}
                      </div>
                    ) : null}

                    {node.snippet ? (
                      <p className='mt-2 line-clamp-3 rounded-lg bg-black/45 p-2 text-[11px] leading-relaxed text-zinc-300'>
                        {node.snippet}
                      </p>
                    ) : null}

                    <div className='mt-2 flex items-center justify-between text-[10px] text-zinc-400'>
                      <span>{node.meta}</span>
                      {node.kind === 'video' ? (
                        <span className='text-[#38BDF8]'>已就绪</span>
                      ) : null}
                    </div>
                  </button>
                )
              })}
            </div>
          )}

          {/* 移动端紧凑节点流（< 768px） */}
          <div className='grid grid-cols-1 gap-3 md:hidden'>
            {preset.nodes.slice(0, compact ? 3 : 5).map((node, i) => {
              const isSelected = node.id === activeNode.id
              return (
                <button
                  key={node.id}
                  type='button'
                  onClick={() => setSelectedId(node.id)}
                  className={`rounded-xl border p-3 text-left transition ${
                    isSelected
                      ? 'border-[#00D2FF]/80 bg-[#151924]'
                      : 'border-white/[0.08] bg-[#111319]'
                  }`}
                >
                  <div className='flex items-center justify-between gap-2'>
                    <span className='text-xs font-semibold text-zinc-100'>
                      0{i + 1} · {node.title}
                    </span>
                    <span className='rounded bg-white/[0.07] px-1.5 py-0.5 text-[10px] font-medium text-zinc-300'>
                      {node.tag}
                    </span>
                  </div>
                  {node.image ? (
                    <div className='mt-2 aspect-[16/9] w-full overflow-hidden rounded-lg border border-white/10'>
                      <img
                        src={node.image}
                        alt={node.title}
                        loading='lazy'
                        className='h-full w-full object-cover'
                      />
                    </div>
                  ) : null}
                  {node.snippet ? (
                    <p className='mt-2 text-xs leading-relaxed text-zinc-300'>
                      {node.snippet}
                    </p>
                  ) : null}
                </button>
              )
            })}
          </div>

          {/* 底部选中节点状态与参数栏（中性暗灰） */}
          <div className='mt-3 flex flex-col justify-between gap-2.5 rounded-xl border border-white/[0.07] bg-[#0b0d12] px-3.5 py-2.5 sm:flex-row sm:items-center'>
            <div className='flex items-center gap-2 text-xs text-zinc-200'>
              <Sparkles className='size-3.5 shrink-0 text-[#00D2FF]' />
              <span className='font-semibold text-white'>
                {activeNode.title}
              </span>
              <span className='text-zinc-500'>· {activeNode.meta}</span>
            </div>
            <div className='flex flex-wrap gap-2'>
              {activeNode.params.map((p) => (
                <span
                  key={p.label}
                  className='rounded-md border border-white/[0.08] bg-white/[0.04] px-2.5 py-1 text-[11px] text-zinc-300'
                >
                  {p.label}：
                  <strong className='font-medium text-white'>{p.value}</strong>
                </span>
              ))}
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}
