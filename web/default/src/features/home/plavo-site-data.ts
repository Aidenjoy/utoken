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
export interface CanvasStageNode {
  id: string
  kind: 'script' | 'character' | 'keyframe' | 'video' | 'export'
  title: string
  tag: string
  x: number
  y: number
  width: number
  accent: string
  image?: string
  snippet?: string
  meta: string
  params: { label: string; value: string }[]
}

export interface CanvasStageEdge {
  from: string
  to: string
  d: string
  highlight?: boolean
}

export interface CanvasStagePreset {
  projectTitle: string
  statusBadge: string
  nodes: CanvasStageNode[]
  edges: CanvasStageEdge[]
}

export const DEFAULT_CANVAS_PRESET: CanvasStagePreset = {
  projectTitle: '深空纪元 · 轨道救援 EP01',
  statusBadge: '多模态节点实时联调',
  nodes: [
    {
      id: 'script',
      kind: 'script',
      title: '剧本分镜提示词',
      tag: 'TEXT',
      x: 2,
      y: 7,
      width: 22,
      accent: '#00D2FF',
      snippet:
        '广角俯拍，雨夜废土工业舱内部，冷蓝弧光在金属穹顶闪烁，主角缓慢转头望向镜头…',
      meta: '12 镜头 · 16:9',
      params: [
        { label: '镜头语言', value: '广角俯拍 / 慢推' },
        { label: '情绪光影', value: '冷蓝体积光' },
      ],
    },
    {
      id: 'character',
      kind: 'character',
      title: '主角三视图锚定',
      tag: 'LOCK',
      x: 2,
      y: 52,
      width: 22,
      accent: '#60A5FA',
      image: '/plavo-canvas/shot-character.webp',
      meta: '身份锁脸 · 0.92',
      params: [
        { label: '角色锚点', value: '面部 + 服装材质锁定' },
        { label: '一致性权重', value: '0.92' },
      ],
    },
    {
      id: 'keyframe-a',
      kind: 'keyframe',
      title: '首帧关键画生成',
      tag: 'IMAGE',
      x: 34,
      y: 8,
      width: 26,
      accent: '#004BFF',
      image: '/plavo-canvas/poster-cyber.jpg',
      meta: '2048×1152 · 首帧',
      params: [
        { label: '分辨率', value: '2048 × 1152' },
        { label: '构图控制', value: '场景深度 + 光影锚定' },
      ],
    },
    {
      id: 'keyframe-b',
      kind: 'keyframe',
      title: '尾帧动作过渡图',
      tag: 'IMAGE',
      x: 34,
      y: 53,
      width: 26,
      accent: '#38BDF8',
      image: '/plavo-canvas/shot-keyframe.webp',
      meta: '2048×1152 · 尾帧',
      params: [
        { label: '参考模式', value: '首尾帧双图约束' },
        { label: '风格一致', value: '已同步主场景圣经' },
      ],
    },
    {
      id: 'video',
      kind: 'video',
      title: 'AI 视频生成与成片',
      tag: 'VIDEO',
      x: 70,
      y: 24,
      width: 28,
      accent: '#00D2FF',
      image: '/plavo-canvas/poster-scifi.jpg',
      meta: '1080P · 24fps · 00:08',
      params: [
        { label: '输出规格', value: '1080P · 24fps · MP4' },
        { label: '音频轨道', value: '原生环境音 + 配音' },
      ],
    },
  ],
  edges: [
    {
      from: 'script',
      to: 'keyframe-a',
      d: 'M 240 115 C 295 115, 290 125, 340 125',
      highlight: true,
    },
    {
      from: 'character',
      to: 'keyframe-a',
      d: 'M 240 340 C 295 340, 295 165, 340 165',
    },
    {
      from: 'character',
      to: 'keyframe-b',
      d: 'M 240 360 C 295 360, 295 355, 340 355',
      highlight: true,
    },
    {
      from: 'keyframe-a',
      to: 'video',
      d: 'M 600 150 C 655 150, 650 225, 700 225',
      highlight: true,
    },
    {
      from: 'keyframe-b',
      to: 'video',
      d: 'M 600 355 C 655 355, 650 275, 700 275',
      highlight: true,
    },
  ],
}

export interface ShowcaseWorkItem {
  id: string
  title: string
  enTitle: string
  categoryLabel: string
  duration: string
  workflowSummary: string
  nodes: string[]
  coverImage: string
}

export interface WorkflowTourItem {
  id: string
  title: string
  enTitle: string
  tagline: string
  description: string
  highlights: string[]
  metrics: { label: string; value: string }[]
  preset: CanvasStagePreset
}

export interface WorkflowCapabilityCard {
  id: string
  title: string
  enTitle: string
  description: string
  tag: string
}

export const SHOWCASE_WORKS: ShowcaseWorkItem[] = [
  {
    id: 'scifi-orbit',
    title: '深空纪元 · 轨道救援',
    enTitle: 'SciFi Short Film',
    categoryLabel: '科幻短片',
    duration: '01:48',
    workflowSummary:
      '剧本分镜 → 宇航服角色锁脸 → 零重力首尾帧 → 电影运镜视频合成',
    nodes: ['剧本拆解', '角色三视图', '首尾帧生图', '视频生成', '音画合成'],
    coverImage: '/plavo-canvas/poster-scifi.jpg',
  },
  {
    id: 'cyber-rain',
    title: '霓虹雨夜 · 赛博追光',
    enTitle: 'Cyberpunk Noir',
    categoryLabel: '赛博朋克',
    duration: '01:12',
    workflowSummary: '雨夜霓虹风格锚定 → 多机位分镜网格 → 高动态镜头推轨生成',
    nodes: ['风格圣经', '场景一致性', '4K 关键帧', '高速运镜视频'],
    coverImage: '/plavo-canvas/poster-cyber.jpg',
  },
  {
    id: 'suspense-shadow',
    title: '暗影迷局 · 悬疑先导片',
    enTitle: 'Suspense Thriller',
    categoryLabel: '悬疑电影',
    duration: '02:05',
    workflowSummary: '低照度硬光美学设定 → 角色情绪连贯控制 → 电影级推拉转场',
    nodes: ['分镜脚本', '光影锚定', '首尾帧过渡', '配乐成片'],
    coverImage: '/plavo-canvas/poster-noir.jpg',
  },
  {
    id: 'future-chronicle',
    title: '未来纪元 · 概念预告片',
    enTitle: 'Future Chronicle',
    categoryLabel: '商业概念片',
    duration: '00:54',
    workflowSummary: '未来都市空间设定 → 批量多景别关键帧 → 1080P 音画同步交付',
    nodes: ['世界观设定', '多景别生图', '视频引擎调度', '母带导出'],
    coverImage: '/plavo-canvas/poster-future.jpg',
  },
]

export const WORKFLOW_TOUR_ITEMS: WorkflowTourItem[] = [
  {
    id: 'script-breakdown',
    title: '剧本与分镜拆解',
    enTitle: 'Text-to-Storyboard',
    tagline: '从一句话灵感自动生成可执行的专业分镜表',
    description:
      '内置影视级导演 Agent，自动将故事梗概拆解为景别、构图、人物调度与镜头时长，并直接映射为画布上的结构化分镜节点。',
    highlights: [
      '自动识别角色、场景与道具资产清单',
      '支持 16:9 / 9:16 / 2.39:1 多画幅分镜排版',
      '一键改写镜头节奏与情绪光影提示词',
    ],
    metrics: [
      { label: '分镜生成耗时', value: '< 15 秒' },
      { label: '单画布节点上限', value: '500+ 节点' },
    ],
    preset: {
      projectTitle: '01 · 剧本与分镜自动拆解',
      statusBadge: 'LLM 导演拆镜',
      edges: [],
      nodes: [
        {
          id: 't1-in',
          kind: 'script',
          title: '一句话故事梗概',
          tag: 'INPUT',
          x: 0,
          y: 0,
          width: 30,
          accent: '#00D2FF',
          snippet:
            '2089 年暴雨夜，退役机械师在废弃轨道站唤醒沉睡的导航 AI，开启最后一次跃迁。',
          meta: '自然语言输入',
          params: [{ label: '解析模式', value: '影视三幕剧' }],
        },
        {
          id: 't1-mid',
          kind: 'script',
          title: '导演 Agent 分镜表',
          tag: 'AGENT',
          x: 0,
          y: 0,
          width: 30,
          accent: '#004BFF',
          snippet:
            '镜 01 极远景俯拍雨夜空间站；镜 02 中景推轨进入控制室；镜 03 特写蓝光点亮瞳孔。',
          meta: '12 镜头 · 45s',
          params: [{ label: '镜头拆解', value: '12 镜含运镜参数' }],
        },
        {
          id: 't1-out',
          kind: 'keyframe',
          title: '批量分镜预览画',
          tag: 'BOARD',
          x: 0,
          y: 0,
          width: 30,
          accent: '#00D2FF',
          image: '/plavo-canvas/poster-scifi.jpg',
          meta: '16:9 宽银幕分镜',
          params: [{ label: '输出画幅', value: '2048 × 1152' }],
        },
      ],
    },
  },
  {
    id: 'infinite-canvas',
    title: '无限画布节点编排',
    enTitle: 'Node-Based Canvas',
    tagline: '非线性可视化拓扑，让复杂多镜头项目井然有序',
    description:
      '告别线性对话框的混乱上下文。在无限画布上自由拖拽、连线、分组与并行生成，每一次分支尝试与版本迭代都清晰可追溯。',
    highlights: [
      '支持上游参考图/视频自动透传给多个下游分支',
      '局部重绘、扩图、抽帧与超分节点无缝串联',
      '本地优先存储 + 云端素材库双向同步',
    ],
    metrics: [
      { label: '并行任务调度', value: '多节点并发' },
      { label: '画布渲染帧率', value: '60fps 流畅缩放' },
    ],
    preset: {
      projectTitle: '02 · 无限画布多分支并行编排',
      statusBadge: '60fps 无限缩放',
      edges: [],
      nodes: [
        {
          id: 't2-in',
          kind: 'keyframe',
          title: '主视觉参考底图',
          tag: 'SOURCE',
          x: 0,
          y: 0,
          width: 30,
          accent: '#00D2FF',
          image: '/plavo-canvas/shot-scene.webp',
          meta: '上游节点 · 1 拖 N',
          params: [{ label: '引用分支', value: '3 路并行派生' }],
        },
        {
          id: 't2-mid',
          kind: 'keyframe',
          title: '局部重绘与光影分支',
          tag: 'BRANCH',
          x: 0,
          y: 0,
          width: 30,
          accent: '#004BFF',
          image: '/plavo-canvas/poster-cyber.jpg',
          meta: '非破坏性迭代',
          params: [{ label: '重绘精度', value: '蒙版边缘羽化' }],
        },
        {
          id: 't2-out',
          kind: 'video',
          title: '多镜头时间线串联',
          tag: 'TIMELINE',
          x: 0,
          y: 0,
          width: 30,
          accent: '#00D2FF',
          image: '/plavo-canvas/poster-future.jpg',
          meta: '已串联 6 镜成片',
          params: [{ label: '同步状态', value: '本地 + 云端已同步' }],
        },
      ],
    },
  },
  {
    id: 'character-lock',
    title: '角色与场景一致性',
    enTitle: 'Character & Scene Lock',
    tagline: '跨镜头锁定主角五官、服饰与空间光影',
    description:
      '通过三视图锚定与共享场景圣经，确保同一角色在不同景别、不同角度与不同光照条件下保持高度统一。',
    highlights: [
      '角色资产库跨项目复用，一键拖入任意分镜',
      '支持多角色同框交互与服装细节锁定',
      '场景空间透视与主色调自动对齐',
    ],
    metrics: [
      { label: '跨镜面部一致率', value: '高保真锁定' },
      { label: '资产复用效率', value: '提升 5×' },
    ],
    preset: {
      projectTitle: '03 · 角色三视图与跨镜头锁脸',
      statusBadge: '身份一致性 0.92',
      edges: [],
      nodes: [
        {
          id: 't3-in',
          kind: 'character',
          title: '角色资产设定卡',
          tag: 'IDENTITY',
          x: 0,
          y: 0,
          width: 30,
          accent: '#60A5FA',
          image: '/plavo-canvas/shot-character.webp',
          meta: '五官 + 服饰锚定',
          params: [{ label: '锁脸权重', value: '0.92' }],
        },
        {
          id: 't3-mid',
          kind: 'keyframe',
          title: '多景别特写验证',
          tag: 'ANGLE',
          x: 0,
          y: 0,
          width: 30,
          accent: '#004BFF',
          image: '/plavo-canvas/poster-noir.jpg',
          meta: '侧脸 / 俯拍 / 逆光',
          params: [{ label: '场景圣经', value: '统一冷色调光源' }],
        },
        {
          id: 't3-out',
          kind: 'video',
          title: '连贯角色动态演绎',
          tag: 'OUTPUT',
          x: 0,
          y: 0,
          width: 30,
          accent: '#00D2FF',
          image: '/plavo-canvas/shot-keyframe.webp',
          meta: '全集身份零漂移',
          params: [{ label: '交付规格', value: '1080P 24fps' }],
        },
      ],
    },
  },
  {
    id: 'video-engine',
    title: '多模态图生视频引擎',
    enTitle: 'Multi-Modal Video Engine',
    tagline: '统一调度主流视频模型，精准掌控首尾帧与音画同步',
    description:
      '聚合多代前沿视频与生图模型，原生支持首帧、首尾帧平滑过渡、镜头运动控制与原生配音音效生成。',
    highlights: [
      '首尾帧双图约束，告别画面崩坏与跳切',
      '支持 480P / 720P / 1080P 多档位灵活交付',
      '生成状态实时追踪，断线重连自动取回成片',
    ],
    metrics: [
      { label: '支持能力', value: '文生 / 图生 / 首尾帧' },
      { label: '音频能力', value: '原生音画同步' },
    ],
    preset: {
      projectTitle: '04 · 首尾帧双锚定与音画同步',
      statusBadge: '多引擎视频调度',
      edges: [],
      nodes: [
        {
          id: 't4-in',
          kind: 'keyframe',
          title: '首帧起始画面',
          tag: 'FIRST FRAME',
          x: 0,
          y: 0,
          width: 30,
          accent: '#00D2FF',
          image: '/plavo-canvas/poster-cyber.jpg',
          meta: '运镜起点锁定',
          params: [{ label: '运镜指令', value: '缓慢推轨 + 环绕' }],
        },
        {
          id: 't4-mid',
          kind: 'keyframe',
          title: '尾帧落幅画面',
          tag: 'LAST FRAME',
          x: 0,
          y: 0,
          width: 30,
          accent: '#004BFF',
          image: '/plavo-canvas/poster-scifi.jpg',
          meta: '动作终点约束',
          params: [{ label: '过渡时长', value: '5s / 8s 可选' }],
        },
        {
          id: 't4-out',
          kind: 'video',
          title: '音画同步高清成片',
          tag: '1080P AUDIO',
          x: 0,
          y: 0,
          width: 30,
          accent: '#00D2FF',
          image: '/plavo-canvas/poster-future.jpg',
          meta: '含环境音与配音',
          params: [{ label: '音画同步', value: '已自动合成' }],
        },
      ],
    },
  },
  {
    id: 'desktop-collab',
    title: '桌面端本地高速协同',
    enTitle: 'Desktop Local-First Studio',
    tagline: 'Windows / macOS 原生客户端，大体积素材零等待',
    description:
      'PLAVO 桌面客户端将工程与高频媒体缓存保存在本地磁盘，结合内置 FFmpeg 媒体运行时与 MCP 外部 Agent 接入，打造专业级生产工作站。',
    highlights: [
      '本地极速读写大体积 4K 图片与视频素材',
      '内置时间线剪辑、帧截取与批量无损导出',
      '支持一键接入外部 AI Agent（MCP 协议）协同制片',
    ],
    metrics: [
      { label: '支持平台', value: 'Win x64 / macOS' },
      { label: '工程安全', value: '本地优先存储' },
    ],
    preset: {
      projectTitle: '05 · 原生桌面工作站高速协同',
      statusBadge: '本地媒体运行时',
      edges: [],
      nodes: [
        {
          id: 't5-in',
          kind: 'script',
          title: '本地 SQLite 工程库',
          tag: 'LOCAL DB',
          x: 0,
          y: 0,
          width: 30,
          accent: '#00D2FF',
          snippet:
            '所有画布节点、历史版本与 4K 媒体缓存均落盘本地，断网可浏览，大文件零上传卡顿。',
          meta: '毫秒级加载',
          params: [{ label: '存储策略', value: '本地优先 + 增量备份' }],
        },
        {
          id: 't5-mid',
          kind: 'keyframe',
          title: '内置 FFmpeg 媒体引擎',
          tag: 'MEDIA',
          x: 0,
          y: 0,
          width: 30,
          accent: '#004BFF',
          image: '/plavo-canvas/shot-scene.webp',
          meta: '抽帧 / 裁剪 / 转码',
          params: [{ label: '加速支持', value: '原生桌面端运行时' }],
        },
        {
          id: 't5-out',
          kind: 'video',
          title: 'MCP 外部 Agent 协同',
          tag: 'MCP CLI',
          x: 0,
          y: 0,
          width: 30,
          accent: '#00D2FF',
          image: '/plavo-canvas/poster-noir.jpg',
          meta: '一键接入外部 AI',
          params: [{ label: '协议标准', value: 'MCP Stdio 实时读写' }],
        },
      ],
    },
  },
]

export const WORKFLOW_CAPABILITY_CARDS: WorkflowCapabilityCard[] = [
  {
    id: 'cap-t2v',
    title: '文字生视频',
    enTitle: 'Text-to-Video',
    tag: '创意直出',
    description: '自然语言描述剧情与镜头运动，快速产出电影感动态样片。',
  },
  {
    id: 'cap-i2v',
    title: '图生视频与首尾帧',
    enTitle: 'Image-to-Video',
    tag: '精准控制',
    description: '锁定首帧与尾帧画面，精确控制人物动作与镜头转场路径。',
  },
  {
    id: 'cap-consistency',
    title: '角色一致性工作流',
    enTitle: 'Identity Control',
    tag: '短剧必备',
    description: '建立角色资产卡片，贯穿全集保持五官、发型与服装稳定。',
  },
  {
    id: 'cap-agent',
    title: '智能画布助手',
    enTitle: 'AI Canvas Agent',
    tag: '自动编排',
    description: '理解当前画布上下文，自动帮你补全分镜节点与优化提示词。',
  },
]
