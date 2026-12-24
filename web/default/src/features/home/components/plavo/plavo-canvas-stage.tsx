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
import { useCallback, useLayoutEffect, useMemo, useRef, useState } from 'react'

import {
  DEFAULT_CANVAS_PRESET,
  type CanvasStageNode,
  type CanvasStagePreset,
} from '../../plavo-site-data'

interface MeasuredEdge {
  key: string
  d: string
  highlight: boolean
}

export function PlavoCanvasStage({
  preset = DEFAULT_CANVAS_PRESET,
  compact = false,
}: {
  preset?: CanvasStagePreset
  /** /workflow 窄栏使用 3 节点 3 列聚焦排布 */
  compact?: boolean
}) {
  const [selectedId, setSelectedId] = useState(
    preset.nodes.at(-1)?.id ?? preset.nodes[0].id
  )
  const activeNode =
    preset.nodes.find((n) => n.id === selectedId) ?? preset.nodes[0]

  const stageRef = useRef<HTMLDivElement | null>(null)
  const portMapRef = useRef(new Map<string, HTMLSpanElement>())
  const [stageSize, setStageSize] = useState({ width: 0, height: 0 })
  const [edges, setEdges] = useState<MeasuredEdge[]>([])

  // 按 3 列自然流式分组：左列（源输入）、中列（中间生成）、右列（终态输出）
  const { leftNodes, midNodes, rightNodes, edgePairs } = useMemo(() => {
    if (compact || preset.nodes.length <= 3) {
      const n0 = preset.nodes[0]
      const n1 = preset.nodes[1]
      const n2 = preset.nodes[2]
      const pairs: { from: string; to: string; highlight: boolean }[] = []
      if (n0 && n1) pairs.push({ from: n0.id, to: n1.id, highlight: true })
      if (n1 && n2) pairs.push({ from: n1.id, to: n2.id, highlight: true })
      return {
        leftNodes: n0 ? [n0] : [],
        midNodes: n1 ? [n1] : [],
        rightNodes: n2 ? [n2] : [],
        edgePairs: pairs,
      }
    }
    const left = preset.nodes.slice(0, 2)
    const mid = preset.nodes.slice(2, 4)
    const right = preset.nodes.slice(4, 5)
    const pairs = preset.edges.map((e) => ({
      from: e.from,
      to: e.to,
      highlight: Boolean(e.highlight),
    }))
    return {
      leftNodes: left,
      midNodes: mid,
      rightNodes: right,
      edgePairs: pairs,
    }
  }, [compact, preset])

  const registerPort = useCallback(
    (portId: string) => (el: HTMLSpanElement | null) => {
      if (el) {
        portMapRef.current.set(portId, el)
      } else {
        portMapRef.current.delete(portId)
      }
    },
    []
  )

  const measureEdges = useCallback(() => {
    const stage = stageRef.current
    if (!stage) return
    const stageRect = stage.getBoundingClientRect()
    if (stageRect.width <= 0 || stageRect.height <= 0) return

    setStageSize({
      width: Math.round(stageRect.width),
      height: Math.round(stageRect.height),
    })

    const next: MeasuredEdge[] = []
    for (const pair of edgePairs) {
      const fromEl = portMapRef.current.get(`${pair.from}:out`)
      const toEl = portMapRef.current.get(`${pair.to}:in`)
      if (!fromEl || !toEl) continue
      const r1 = fromEl.getBoundingClientRect()
      const r2 = toEl.getBoundingClientRect()
      const x1 = r1.left - stageRect.left + r1.width / 2
      const y1 = r1.top - stageRect.top + r1.height / 2
      const x2 = r2.left - stageRect.left + r2.width / 2
      const y2 = r2.top - stageRect.top + r2.height / 2
      const dx = Math.max(40, Math.abs(x2 - x1) * 0.45)
      next.push({
        key: `${pair.from}-${pair.to}`,
        d: `M ${x1} ${y1} C ${x1 + dx} ${y1}, ${x2 - dx} ${y2}, ${x2} ${y2}`,
        highlight: pair.highlight,
      })
    }
    setEdges(next)
  }, [edgePairs])

  useLayoutEffect(() => {
    measureEdges()
    const stage = stageRef.current
    if (!stage || typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(() => measureEdges())
    ro.observe(stage)
    window.addEventListener('resize', measureEdges)
    if (document.fonts?.ready) {
      document.fonts.ready.then(() => measureEdges()).catch(() => undefined)
    }
    return () => {
      ro.disconnect()
      window.removeEventListener('resize', measureEdges)
    }
  }, [measureEdges])

  const renderNodeCard = (
    node: CanvasStageNode,
    column: 'left' | 'mid' | 'right'
  ) => {
    const isSelected = node.id === activeNode.id
    const showIn = column === 'mid' || column === 'right'
    const showOut = column === 'left' || column === 'mid'

    return (
      <button
        key={node.id}
        type='button'
        onClick={() => setSelectedId(node.id)}
        className={`relative w-full rounded-xl border p-3 text-left transition-all ${
          isSelected
            ? 'z-20 border-[#00D2FF]/85 bg-[#151924] shadow-[0_0_24px_rgba(0,75,255,0.26)]'
            : 'z-10 border-white/[0.09] bg-[#111319] hover:border-white/25'
        }`}
      >
        {/* 语义准确的输入/输出端口圆点 */}
        {showIn ? (
          <span
            ref={registerPort(`${node.id}:in`)}
            data-port-id={`${node.id}:in`}
            className='absolute top-1/2 -left-1.5 size-3 -translate-y-1/2 rounded-full border-2 border-[#090b10] bg-[#00D2FF]'
            aria-hidden='true'
          />
        ) : null}
        {showOut ? (
          <span
            ref={registerPort(`${node.id}:out`)}
            data-port-id={`${node.id}:out`}
            className='absolute top-1/2 -right-1.5 size-3 -translate-y-1/2 rounded-full border-2 border-[#090b10] bg-[#2563EB]'
            aria-hidden='true'
          />
        ) : null}

        <div className='flex items-center justify-between gap-2'>
          <span className='text-xs font-semibold text-zinc-100'>
            {node.title}
          </span>
          <span className='shrink-0 rounded bg-white/[0.07] px-1.5 py-0.5 text-[10px] font-semibold text-zinc-300'>
            {node.tag}
          </span>
        </div>

        {node.image ? (
          <div className='relative mt-2.5 aspect-video w-full overflow-hidden rounded-lg border border-white/10 bg-black'>
            <img
              src={node.image}
              alt={node.title}
              loading='lazy'
              onLoad={measureEdges}
              className='h-full w-full object-cover'
            />
            {node.kind === 'video' ? (
              <span className='absolute inset-0 flex items-center justify-center bg-black/25'>
                <span className='flex size-9 items-center justify-center rounded-full bg-[#004BFF] text-white shadow-lg'>
                  <Play className='size-4 fill-current' />
                </span>
              </span>
            ) : null}
          </div>
        ) : null}

        {node.snippet ? (
          <p className='mt-2.5 rounded-lg bg-black/45 p-2.5 text-xs leading-relaxed text-zinc-300'>
            {node.snippet}
          </p>
        ) : null}

        <div className='mt-2.5 flex items-center justify-between text-[11px] text-zinc-400'>
          <span>{node.meta}</span>
          {node.kind === 'video' ? (
            <span className='font-medium text-[#38BDF8]'>已就绪</span>
          ) : null}
        </div>
      </button>
    )
  }

  return (
    <div className='plavo-window'>
      {/* 桌面工作台顶栏 */}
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

      {/* 主体：左侧工具轨 + 右侧 3 列自然流式画布舞台 */}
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
          {/* 桌面端 3 列 CSS Grid 自然流式舞台（height: auto，零重叠、零裁切） */}
          <div
            ref={stageRef}
            className={`relative hidden w-full rounded-xl border border-white/[0.07] bg-[#090b10] p-5 md:grid md:items-center ${
              compact
                ? 'md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)] md:gap-x-9'
                : 'md:grid-cols-[minmax(0,1fr)_minmax(0,1.12fr)_minmax(0,1.25fr)] md:gap-x-12'
            }`}
          >
            {/* 精确像素 SVG 覆盖层（1:1 匹配舞台实际宽高，不拉伸失真） */}
            {stageSize.width > 0 && stageSize.height > 0 ? (
              <svg
                width={stageSize.width}
                height={stageSize.height}
                className='pointer-events-none absolute inset-0 z-10'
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
                {edges.map((edge) => (
                  <path
                    key={edge.key}
                    d={edge.d}
                    fill='none'
                    stroke={
                      edge.highlight
                        ? 'url(#plavo-edge-glow)'
                        : 'rgba(255, 255, 255, 0.22)'
                    }
                    strokeWidth={edge.highlight ? 2.2 : 1.5}
                    strokeDasharray={edge.highlight ? undefined : '5 5'}
                  />
                ))}
              </svg>
            ) : null}

            <div className='flex flex-col gap-5'>
              {leftNodes.map((n) => renderNodeCard(n, 'left'))}
            </div>
            <div className='flex flex-col gap-5'>
              {midNodes.map((n) => renderNodeCard(n, 'mid'))}
            </div>
            <div className='flex flex-col gap-5'>
              {rightNodes.map((n) => renderNodeCard(n, 'right'))}
            </div>
          </div>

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
                    <div className='mt-2 aspect-video w-full overflow-hidden rounded-lg border border-white/10'>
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

          {/* 底部选中节点状态与参数栏 */}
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
