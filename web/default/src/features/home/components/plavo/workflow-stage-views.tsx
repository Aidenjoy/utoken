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
  ArrowLeftRight,
  CheckCircle2,
  Cpu,
  Download,
  Film,
  HardDrive,
  Lock,
  Play,
  Sliders,
  Sparkles,
  Volume2,
} from 'lucide-react'
import { useCallback, useLayoutEffect, useRef, useState } from 'react'

/* ---------- Tab 01：剧本与分镜拆解（分镜板模式） ---------- */
const STORYBOARD_SHOTS = [
  {
    id: 'shot-1',
    code: 'SHOT 01',
    framing: '极远景 · 俯拍',
    duration: '04.0s',
    image: '/plavo-canvas/poster-scifi.jpg',
    prompt: '暴雨夜轨道站全景，冷蓝体积光穿透金属穹顶，慢推镜头。',
  },
  {
    id: 'shot-2',
    code: 'SHOT 02',
    framing: '中景 · 推轨',
    duration: '05.5s',
    image: '/plavo-canvas/poster-cyber.jpg',
    prompt: '霓虹雨夜长街，主角穿过湿滑反光地面，景深虚化背景。',
  },
  {
    id: 'shot-3',
    code: 'SHOT 03',
    framing: '近景 · 侧逆光',
    duration: '03.5s',
    image: '/plavo-canvas/poster-noir.jpg',
    prompt: '暗调室内硬光勾勒轮廓，人物警觉回望，微弱呼吸感。',
  },
  {
    id: 'shot-4',
    code: 'SHOT 04',
    framing: '特写 · 升格',
    duration: '04.5s',
    image: '/plavo-canvas/poster-future.jpg',
    prompt: '未来控制台全息蓝光点亮瞳孔，镜头缓慢拉升定格。',
  },
]

function ScriptStoryboardView() {
  const [activeShot, setActiveShot] = useState(STORYBOARD_SHOTS[0].id)

  return (
    <div className='grid grid-cols-1 gap-5 lg:grid-cols-12'>
      {/* 左列 ~34%：导演剧本输入 + 3 条结构化标签 */}
      <div className='flex flex-col justify-between gap-4 rounded-xl border border-white/[0.08] bg-[#11141c] p-4 lg:col-span-4'>
        <div>
          <div className='flex items-center justify-between text-xs text-zinc-400'>
            <span className='font-semibold text-zinc-200'>导演剧本输入</span>
            <span className='rounded bg-white/[0.06] px-2 py-0.5 text-[10px] text-zinc-300'>
              LLM 拆镜引擎
            </span>
          </div>
          <div className='mt-3 rounded-lg border border-white/[0.07] bg-black/45 p-3.5 text-xs leading-relaxed text-zinc-300'>
            「2089
            年暴雨夜，退役机械师潜入废弃轨道控制室，重启沉睡的深空导航核心。冷蓝霓虹映照潮湿金属舱壁，镜头从全景缓推至人物瞳孔特写……」
          </div>
          <div className='mt-4 space-y-2'>
            {[
              '自动提取角色 / 场景 / 道具资产清单',
              '自动切分景别、运镜方式与镜头时长',
              '原生支持 2.39:1 宽银幕 / 16:9 / 9:16',
            ].map((tag) => (
              <div
                key={tag}
                className='flex items-center gap-2 rounded-lg border border-white/[0.07] bg-white/[0.03] px-3 py-2 text-xs text-zinc-300'
              >
                <CheckCircle2 className='size-3.5 shrink-0 text-[#00D2FF]' />
                <span>{tag}</span>
              </div>
            ))}
          </div>
        </div>
        <div className='flex items-center justify-between border-t border-white/[0.07] pt-3 text-[11px] text-zinc-400'>
          <span>已生成 4 组关键分镜</span>
          <span className='text-[#38BDF8]'>画幅 2.39:1</span>
        </div>
      </div>

      {/* 右列 ~66%：2x2 电影分镜网格 */}
      <div className='grid grid-cols-1 gap-3.5 sm:grid-cols-2 lg:col-span-8'>
        {STORYBOARD_SHOTS.map((shot) => {
          const selected = shot.id === activeShot
          return (
            <button
              key={shot.id}
              type='button'
              onClick={() => setActiveShot(shot.id)}
              className={`group overflow-hidden rounded-xl border bg-[#11141c] text-left transition ${
                selected
                  ? 'border-[#00D2FF]/75 shadow-[0_0_24px_rgba(0,75,255,0.2)]'
                  : 'border-white/[0.08] hover:border-white/20'
              }`}
            >
              <div className='relative aspect-video w-full overflow-hidden bg-black'>
                <img
                  src={shot.image}
                  alt={shot.code}
                  loading='lazy'
                  className='h-full w-full object-cover transition duration-300 group-hover:scale-105'
                />
                <span className='absolute top-2 left-2 rounded-md bg-black/75 px-2 py-0.5 text-[10px] font-medium text-zinc-200 backdrop-blur'>
                  {shot.framing}
                </span>
                <span className='absolute top-2 right-2 rounded-md bg-black/75 px-1.5 py-0.5 text-[10px] text-zinc-300'>
                  {shot.duration}
                </span>
              </div>
              <div className='p-3'>
                <div className='flex items-center justify-between text-xs'>
                  <span className='font-semibold text-white'>{shot.code}</span>
                  <span className='text-[10px] text-zinc-500'>分镜提示词</span>
                </div>
                <p className='mt-1 line-clamp-2 text-[11px] leading-relaxed text-zinc-400'>
                  {shot.prompt}
                </p>
              </div>
            </button>
          )
        })}
      </div>
    </div>
  )
}

/* ---------- Tab 02：无限画布节点编排（1 拖 N 分支拓扑 + 实时像素 SVG 连线） ---------- */
interface MeasuredEdge {
  key: string
  d: string
  highlight: boolean
}

function BranchTopologyView() {
  const [activeBranch, setActiveBranch] = useState<'a' | 'b'>('a')
  const stageRef = useRef<HTMLDivElement | null>(null)
  const portMapRef = useRef(new Map<string, HTMLSpanElement>())
  const [size, setSize] = useState({ width: 0, height: 0 })
  const [edges, setEdges] = useState<MeasuredEdge[]>([])

  const regPort = useCallback(
    (id: string) => (el: HTMLSpanElement | null) => {
      if (el) portMapRef.current.set(id, el)
      else portMapRef.current.delete(id)
    },
    []
  )

  const measure = useCallback(() => {
    const stage = stageRef.current
    if (!stage) return
    const sr = stage.getBoundingClientRect()
    if (sr.width <= 0 || sr.height <= 0) return
    setSize({ width: Math.round(sr.width), height: Math.round(sr.height) })

    const pairs = [
      { from: 'src:out', to: 'branch-a:in', highlight: activeBranch === 'a' },
      { from: 'src:out', to: 'branch-b:in', highlight: activeBranch === 'b' },
      { from: 'branch-a:out', to: 'merge:in', highlight: activeBranch === 'a' },
      { from: 'branch-b:out', to: 'merge:in', highlight: activeBranch === 'b' },
    ]
    const next: MeasuredEdge[] = []
    for (const p of pairs) {
      const a = portMapRef.current.get(p.from)
      const b = portMapRef.current.get(p.to)
      if (!a || !b) continue
      const r1 = a.getBoundingClientRect()
      const r2 = b.getBoundingClientRect()
      const x1 = r1.left - sr.left + r1.width / 2
      const y1 = r1.top - sr.top + r1.height / 2
      const x2 = r2.left - sr.left + r2.width / 2
      const y2 = r2.top - sr.top + r2.height / 2
      const dx = Math.max(40, Math.abs(x2 - x1) * 0.45)
      next.push({
        key: `${p.from}-${p.to}`,
        d: `M ${x1} ${y1} C ${x1 + dx} ${y1}, ${x2 - dx} ${y2}, ${x2} ${y2}`,
        highlight: p.highlight,
      })
    }
    setEdges(next)
  }, [activeBranch])

  useLayoutEffect(() => {
    measure()
    const stage = stageRef.current
    if (!stage || typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(() => measure())
    ro.observe(stage)
    window.addEventListener('resize', measure)
    return () => {
      ro.disconnect()
      window.removeEventListener('resize', measure)
    }
  }, [measure])

  return (
    <div
      ref={stageRef}
      className='relative grid grid-cols-1 items-center gap-6 md:grid-cols-[minmax(0,1fr)_minmax(0,1.15fr)_minmax(0,1.1fr)] md:gap-x-12'
    >
      {size.width > 0 && size.height > 0 ? (
        <svg
          width={size.width}
          height={size.height}
          className='pointer-events-none absolute inset-0 z-10 hidden md:block'
          aria-hidden='true'
        >
          {edges.map((e) => (
            <path
              key={e.key}
              d={e.d}
              fill='none'
              stroke={e.highlight ? '#00D2FF' : 'rgba(255, 255, 255, 0.28)'}
              strokeWidth={e.highlight ? 2.2 : 1.5}
              strokeDasharray={e.highlight ? undefined : '5 5'}
            />
          ))}
        </svg>
      ) : null}

      {/* 左列：1 个主视觉参考源节点（仅右侧输出端口） */}
      <div className='relative z-20 rounded-xl border border-white/[0.1] bg-[#11141c] p-3.5'>
        <span
          ref={regPort('src:out')}
          className='absolute top-1/2 -right-1.5 hidden size-3 -translate-y-1/2 rounded-full border-2 border-[#0d1017] bg-[#00D2FF] md:block'
          aria-hidden='true'
        />
        <div className='flex items-center justify-between text-xs'>
          <span className='font-semibold text-white'>主视觉参考源节点</span>
          <span className='rounded bg-white/[0.06] px-1.5 py-0.5 text-[10px] text-zinc-300'>
            SOURCE
          </span>
        </div>
        <div className='mt-2.5 aspect-video overflow-hidden rounded-lg border border-white/10'>
          <img
            src='/plavo-canvas/poster-scifi.jpg'
            alt='主视觉参考源'
            onLoad={measure}
            className='h-full w-full object-cover'
          />
        </div>
        <div className='mt-2 text-[11px] text-zinc-400'>
          1 拖 N 并行透传 · 锁定基础构图与景深
        </div>
      </div>

      {/* 中列：上下并行 2 个分支节点（左右双端口） */}
      <div className='z-20 flex flex-col gap-5'>
        <button
          type='button'
          onClick={() => setActiveBranch('a')}
          className={`relative rounded-xl border p-3.5 text-left transition ${
            activeBranch === 'a'
              ? 'border-[#00D2FF]/80 bg-[#151a26] shadow-[0_0_24px_rgba(0,75,255,0.22)]'
              : 'border-white/[0.08] bg-[#11141c] hover:border-white/20'
          }`}
        >
          <span
            ref={regPort('branch-a:in')}
            className='absolute top-1/2 -left-1.5 hidden size-3 -translate-y-1/2 rounded-full border-2 border-[#0d1017] bg-[#00D2FF] md:block'
            aria-hidden='true'
          />
          <span
            ref={regPort('branch-a:out')}
            className='absolute top-1/2 -right-1.5 hidden size-3 -translate-y-1/2 rounded-full border-2 border-[#0d1017] bg-[#2563EB] md:block'
            aria-hidden='true'
          />
          <div className='flex items-center justify-between text-xs'>
            <span className='font-semibold text-white'>光影重绘分支 A</span>
            <span className='text-[10px] text-[#38BDF8]'>点击切换链路</span>
          </div>
          <div className='mt-2 aspect-video overflow-hidden rounded-lg border border-white/10'>
            <img
              src='/plavo-canvas/poster-cyber.jpg'
              alt='光影重绘分支 A'
              onLoad={measure}
              className='h-full w-full object-cover'
            />
          </div>
        </button>

        <button
          type='button'
          onClick={() => setActiveBranch('b')}
          className={`relative rounded-xl border p-3.5 text-left transition ${
            activeBranch === 'b'
              ? 'border-[#00D2FF]/80 bg-[#151a26] shadow-[0_0_24px_rgba(0,75,255,0.22)]'
              : 'border-white/[0.08] bg-[#11141c] hover:border-white/20'
          }`}
        >
          <span
            ref={regPort('branch-b:in')}
            className='absolute top-1/2 -left-1.5 hidden size-3 -translate-y-1/2 rounded-full border-2 border-[#0d1017] bg-[#00D2FF] md:block'
            aria-hidden='true'
          />
          <span
            ref={regPort('branch-b:out')}
            className='absolute top-1/2 -right-1.5 hidden size-3 -translate-y-1/2 rounded-full border-2 border-[#0d1017] bg-[#2563EB] md:block'
            aria-hidden='true'
          />
          <div className='flex items-center justify-between text-xs'>
            <span className='font-semibold text-white'>运镜扩展分支 B</span>
            <span className='text-[10px] text-zinc-400'>点击切换链路</span>
          </div>
          <div className='mt-2 aspect-video overflow-hidden rounded-lg border border-white/10'>
            <img
              src='/plavo-canvas/poster-noir.jpg'
              alt='运镜扩展分支 B'
              onLoad={measure}
              className='h-full w-full object-cover'
            />
          </div>
        </button>
      </div>

      {/* 右列：1 个成片时间线汇合节点（仅左侧输入端口） */}
      <div className='relative z-20 rounded-xl border border-white/[0.1] bg-[#11141c] p-3.5'>
        <span
          ref={regPort('merge:in')}
          className='absolute top-1/2 -left-1.5 hidden size-3 -translate-y-1/2 rounded-full border-2 border-[#0d1017] bg-[#00D2FF] md:block'
          aria-hidden='true'
        />
        <div className='flex items-center justify-between text-xs'>
          <span className='font-semibold text-white'>成片时间线汇合</span>
          <span className='rounded bg-white/[0.06] px-1.5 py-0.5 text-[10px] text-[#38BDF8]'>
            分支 {activeBranch.toUpperCase()} 激活
          </span>
        </div>
        <div className='mt-2.5 aspect-video overflow-hidden rounded-lg border border-white/10'>
          <img
            src={
              activeBranch === 'a'
                ? '/plavo-canvas/poster-future.jpg'
                : '/plavo-canvas/poster-noir.jpg'
            }
            alt='成片时间线汇合'
            onLoad={measure}
            className='h-full w-full object-cover'
          />
        </div>
        <div className='mt-2 text-[11px] text-zinc-400'>
          非破坏性版本对比 · 实时切换分支输出
        </div>
      </div>
    </div>
  )
}

/* ---------- Tab 03：角色与场景一致性（角色档案 + 3 场景对照模式） ---------- */
function CharacterConsistencyView() {
  return (
    <div className='grid grid-cols-1 gap-5 lg:grid-cols-12'>
      <div className='rounded-xl border border-white/[0.08] bg-[#11141c] p-4 lg:col-span-4'>
        <div className='flex items-center justify-between text-xs'>
          <span className='font-semibold text-white'>主角设定主卡</span>
          <span className='inline-flex items-center gap-1 text-[#00D2FF]'>
            <Lock className='size-3' />
            92% 锁定
          </span>
        </div>
        <div className='mt-3 aspect-[4/3] overflow-hidden rounded-lg border border-white/10 bg-black'>
          <img
            src='/plavo-canvas/shot-character.webp'
            alt='主角设定主卡'
            className='h-full w-full object-cover'
          />
        </div>
        <div className='mt-3 space-y-2 text-xs'>
          {[
            { label: '五官特征锚定', status: '已开启' },
            { label: '服装材质与配色', status: '已开启' },
            { label: '主场景色温圣经', status: '已开启' },
          ].map((item) => (
            <div
              key={item.label}
              className='flex items-center justify-between rounded-lg bg-white/[0.03] px-3 py-1.5'
            >
              <span className='text-zinc-300'>{item.label}</span>
              <span className='text-[11px] font-medium text-[#38BDF8]'>
                {item.status}
              </span>
            </div>
          ))}
        </div>
      </div>

      <div className='flex flex-col justify-between gap-4 lg:col-span-8'>
        <div className='grid grid-cols-1 gap-3.5 sm:grid-cols-3'>
          {[
            {
              scene: '场景 A · 雨夜街道',
              shot: '中景跟拍',
              image: '/plavo-canvas/poster-cyber.jpg',
            },
            {
              scene: '场景 B · 轨道舱内',
              shot: '远景俯拍',
              image: '/plavo-canvas/poster-scifi.jpg',
            },
            {
              scene: '场景 C · 逆光特写',
              shot: '面部特写',
              image: '/plavo-canvas/poster-noir.jpg',
            },
          ].map((card) => (
            <div
              key={card.scene}
              className='overflow-hidden rounded-xl border border-white/[0.08] bg-[#11141c]'
            >
              <div className='aspect-video overflow-hidden bg-black'>
                <img
                  src={card.image}
                  alt={card.scene}
                  className='h-full w-full object-cover'
                />
              </div>
              <div className='p-3'>
                <div className='text-xs font-semibold text-white'>
                  {card.scene}
                </div>
                <div className='mt-0.5 text-[11px] text-zinc-400'>
                  {card.shot} · 身份零漂移
                </div>
              </div>
            </div>
          ))}
        </div>

        <div className='rounded-xl border border-white/[0.08] bg-[#11141c] p-4'>
          <div className='flex items-center justify-between text-xs'>
            <span className='text-zinc-300'>跨镜头身份连贯性评分</span>
            <span className='font-semibold text-white'>92% · 电影级稳定</span>
          </div>
          <div className='mt-2.5 h-2 w-full overflow-hidden rounded-full bg-white/10'>
            <div className='h-full w-[92%] rounded-full bg-gradient-to-r from-[#004BFF] to-[#00D2FF]' />
          </div>
        </div>
      </div>
    </div>
  )
}

/* ---------- Tab 04：多模态图生视频引擎（首尾帧 + 宽银幕播放器 + 3 轨时间线） ---------- */
function VideoEngineTimelineView() {
  return (
    <div className='grid grid-cols-1 gap-5 lg:grid-cols-12'>
      {/* 左 32%：首帧 + 尾帧输入 + 运镜参数 */}
      <div className='flex flex-col gap-3.5 lg:col-span-4'>
        <div className='rounded-xl border border-white/[0.08] bg-[#11141c] p-3'>
          <div className='flex items-center justify-between text-xs'>
            <span className='font-semibold text-white'>首帧输入</span>
            <span className='text-[10px] text-zinc-400'>00:00.0</span>
          </div>
          <div className='mt-2 aspect-video overflow-hidden rounded-lg border border-white/10'>
            <img
              src='/plavo-canvas/poster-cyber.jpg'
              alt='首帧输入'
              className='h-full w-full object-cover'
            />
          </div>
        </div>
        <div className='rounded-xl border border-white/[0.08] bg-[#11141c] p-3'>
          <div className='flex items-center justify-between text-xs'>
            <span className='font-semibold text-white'>尾帧输入</span>
            <span className='text-[10px] text-zinc-400'>00:08.0</span>
          </div>
          <div className='mt-2 aspect-video overflow-hidden rounded-lg border border-white/10'>
            <img
              src='/plavo-canvas/poster-future.jpg'
              alt='尾帧输入'
              className='h-full w-full object-cover'
            />
          </div>
        </div>
        <div className='flex flex-wrap gap-2 text-[11px]'>
          {['缓慢推镜', '24fps', '1080P', '音画同步'].map((tag) => (
            <span
              key={tag}
              className='rounded-md border border-white/10 bg-white/[0.04] px-2.5 py-1 text-zinc-300'
            >
              {tag}
            </span>
          ))}
        </div>
      </div>

      {/* 右 68%：16:9 宽银幕预览器 + 底部 3 轨迷你时间线 */}
      <div className='flex flex-col gap-3.5 lg:col-span-8'>
        <div className='relative aspect-video overflow-hidden rounded-xl border border-white/10 bg-black'>
          <img
            src='/plavo-canvas/poster-scifi.jpg'
            alt='宽银幕视频预览器'
            className='h-full w-full object-cover'
          />
          <div className='absolute inset-0 flex items-center justify-center bg-black/25'>
            <span className='flex size-14 items-center justify-center rounded-full bg-[#004BFF] text-white shadow-[0_0_32px_rgba(0,75,255,0.6)]'>
              <Play className='size-6 fill-current' />
            </span>
          </div>
          <div className='absolute top-3 left-3 rounded-md bg-black/70 px-2.5 py-1 text-xs font-medium text-white backdrop-blur'>
            1080P · 24fps · 首尾帧双锚定
          </div>
        </div>

        {/* 3 轨迷你时间线 */}
        <div className='space-y-2 rounded-xl border border-white/[0.08] bg-[#11141c] p-3.5 text-[11px]'>
          <div className='flex items-center gap-3'>
            <span className='inline-flex w-20 shrink-0 items-center gap-1.5 text-zinc-400'>
              <Film className='size-3.5 text-[#00D2FF]' />
              画面帧轨
            </span>
            <div className='h-5 flex-1 rounded border border-[#00D2FF]/30 bg-gradient-to-r from-[#004BFF]/40 via-[#00D2FF]/35 to-[#2563EB]/40' />
          </div>
          <div className='flex items-center gap-3'>
            <span className='inline-flex w-20 shrink-0 items-center gap-1.5 text-zinc-400'>
              <Volume2 className='size-3.5 text-emerald-400' />
              环境音轨
            </span>
            <div className='h-5 flex-1 rounded border border-emerald-400/25 bg-emerald-500/20' />
          </div>
          <div className='flex items-center gap-3'>
            <span className='inline-flex w-20 shrink-0 items-center gap-1.5 text-zinc-400'>
              <Sliders className='size-3.5 text-violet-400' />
              运镜曲线
            </span>
            <div className='h-5 flex-1 rounded border border-indigo-400/25 bg-indigo-500/20' />
          </div>
        </div>
      </div>
    </div>
  )
}

/* ---------- Tab 05：桌面端本地高速协同（双层数据流架构模式） ---------- */
function DesktopLocalSyncView() {
  return (
    <div className='space-y-4'>
      <div className='grid grid-cols-1 items-center gap-4 md:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)]'>
        <div className='rounded-xl border border-white/[0.09] bg-[#11141c] p-4'>
          <div className='flex items-center gap-2 text-xs font-semibold text-white'>
            <HardDrive className='size-4 text-[#00D2FF]' />
            <span>本地项目库 · 0ms 瞬时加载</span>
          </div>
          <p className='mt-2 text-xs leading-relaxed text-zinc-400'>
            工程数据与 4K 媒体缓存直接保存在本地磁盘，内置 FFmpeg
            运行时，大体积素材缩放剪辑零上传卡顿。
          </p>
        </div>

        <div className='hidden items-center justify-center text-[#00D2FF] md:flex'>
          <ArrowLeftRight className='size-5' />
        </div>

        <div className='rounded-xl border border-white/[0.09] bg-[#11141c] p-4'>
          <div className='flex items-center gap-2 text-xs font-semibold text-white'>
            <Cpu className='size-4 text-[#60A5FA]' />
            <span>多模型云端并发调度</span>
          </div>
          <p className='mt-2 text-xs leading-relaxed text-zinc-400'>
            统一接入前沿生图与视频模型队列，支持断线重连自动取回成片与 MCP 外部
            AI Agent 协同读写。
          </p>
        </div>
      </div>

      <div className='flex flex-col justify-between gap-4 rounded-xl border border-white/[0.08] bg-[#11141c] p-4 sm:flex-row sm:items-center'>
        <div className='flex items-center gap-2.5'>
          <Sparkles className='size-4 shrink-0 text-[#00D2FF]' />
          <span className='text-xs text-zinc-300'>
            支持 Windows x64、macOS (Apple Silicon / Intel) 原生安装包与一键更新
          </span>
        </div>
        <a
          href='/#download'
          className='plavo-btn plavo-btn--primary plavo-btn--sm shrink-0'
        >
          <Download width={15} height={15} />
          前往下载桌面端
        </a>
      </div>
    </div>
  )
}

export function WorkflowStageView({ tabId }: { tabId: string }) {
  switch (tabId) {
    case 'script-breakdown':
      return <ScriptStoryboardView />
    case 'infinite-canvas':
      return <BranchTopologyView />
    case 'character-lock':
      return <CharacterConsistencyView />
    case 'video-engine':
      return <VideoEngineTimelineView />
    case 'desktop-collab':
      return <DesktopLocalSyncView />
    default:
      return <ScriptStoryboardView />
  }
}
