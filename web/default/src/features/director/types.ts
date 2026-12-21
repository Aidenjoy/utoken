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
// ============================================================================
// 视频工厂（Video Factory）类型定义，与后端 model/director*.go 的 JSON 字段对应
// ============================================================================

export type DirectorCategory = 'drama' | 'ecommerce' | 'ad' | 'daily'

export type DirectorGenStatus = 'pending' | 'processing' | 'success' | 'failed'

export interface ApiResponse<T> {
  success: boolean
  message?: string
  data?: T
}

export interface PageResult<T> {
  list: T[]
  total: number
  page: number
  pageSize: number
}

// ----------------------------------------------------------------------------
// 项目与分集
// ----------------------------------------------------------------------------

export interface DirectorProject {
  id: number
  createdAt: number
  updatedAt: number
  userId: number
  title: string
  category: DirectorCategory
  description: string
  genre: string
  style: string
  totalEpisodes: number
  status: string
  thumbnail: string
  tags: string
}

export interface DirectorProjectWithStats extends DirectorProject {
  episodeCount: number
  characterCount: number
  sceneCount: number
  username?: string // 归属用户名（仅管理员视图返回）
}

export interface DirectorCharacter {
  id: number
  createdAt: number
  updatedAt: number
  userId: number
  projectId: number
  name: string
  role: string
  prompt: string
  imageUrl: string
  source: string
}

export interface DirectorScene {
  id: number
  createdAt: number
  updatedAt: number
  userId: number
  projectId: number
  episodeId?: number | null
  location: string
  time: string
  prompt: string
  imageUrl: string
  source: string
  status: string
}

export interface DirectorProp {
  id: number
  createdAt: number
  updatedAt: number
  userId: number
  projectId: number
  name: string
  type: string
  prompt: string
  imageUrl: string
  source: string
  status: string
}

export interface DirectorEpisode {
  id: number
  createdAt: number
  updatedAt: number
  userId: number
  projectId: number
  episodeNumber: number
  title: string
  description: string
  content: string
  scriptContent: string
  targetDuration: number
  aspectRatio: string
  resolution: string
  metadata: string
  status: string
  characters?: DirectorCharacter[]
  scenes?: DirectorScene[]
}

// ----------------------------------------------------------------------------
// 分镜与生成任务
// ----------------------------------------------------------------------------

export interface DirectorStoryboard {
  id: number
  createdAt: number
  updatedAt: number
  userId: number
  episodeId: number
  sceneId?: number | null
  storyboardNumber: number
  title: string
  location: string
  time: string
  shotType: string
  angle: string
  movement: string
  result: string
  imagePrompt: string
  videoPrompt: string
  bgmPrompt: string
  duration: number
  firstFrameImage: string
  videoUrl: string
  status: string
  characters?: DirectorCharacter[]
}

export interface DirectorImageGeneration {
  id: number
  createdAt: number
  updatedAt: number
  userId: number
  storyboardId?: number | null
  projectId?: number | null
  sceneId?: number | null
  characterId?: number | null
  propId?: number | null
  imageType: string
  prompt: string
  model: string
  size: string
  imageUrl: string
  status: DirectorGenStatus
  taskId: string
  errorMsg: string
  referenceImages: string
  completedAt?: number | null
}

export interface DirectorVideoGeneration {
  id: number
  createdAt: number
  updatedAt: number
  userId: number
  storyboardId?: number | null
  projectId?: number | null
  prompt: string
  model: string
  referenceMode: string
  firstFrameUrl: string
  lastFrameUrl: string
  referenceImageUrls: string
  duration: number
  resolution: string
  aspectRatio: string
  videoUrl: string
  status: DirectorGenStatus
  taskId: string
  errorMsg: string
  completedAt?: number | null
}

// ----------------------------------------------------------------------------
// 剪辑
// ----------------------------------------------------------------------------

export interface DirectorEditProject {
  id: number
  createdAt: number
  updatedAt: number
  userId: number
  episodeId: number
  projectId: number
  name: string
  timeline: string
  status: string
  outputUrl: string
  progress: number
  errorMsg: string
}

// ----------------------------------------------------------------------------
// 素材库
// ----------------------------------------------------------------------------

// 工作台归档业务分类，服务端根据专用路由决定素材来源。
export type WorkbenchScene = 'try-on' | 'viral-hero' | 'viral-design'

/** 服务端记录的来源，可作精确筛选，不属于上传表单。 */
export interface AssetOrigin {
  sourceModule?: string
  sourceType?: string
  sourceAction?: string
  sourceClient?: string
}

export interface DirectorAsset extends AssetOrigin {
  id: number
  createdAt: number
  updatedAt: number
  userId: number
  projectId?: number | null
  episodeId?: number | null
  storyboardId?: number | null
  name: string
  type: string
  category: string
  scene: string
  url: string
  fileSize: number
  width: number
  height: number
  duration: number
  isFavorite: boolean
  username?: string // 归属用户名（仅管理员视图返回）
}

export interface DirectorAssetCategory {
  id: number
  createdAt: number
  updatedAt: number
  userId: number
  name: string
}

export interface AssetListParams extends AssetOrigin {
  projectId?: number
  episodeId?: number
  type?: string
  category?: string
  scene?: string
  userId?: number // 管理员归属过滤：缺省=自己，0=全部，N=指定用户
  p?: number
  page_size?: number
}

// ----------------------------------------------------------------------------
// 模型设定与流水线
// ----------------------------------------------------------------------------

/** 各能力绑定的模型服务与模型；服务归属由后端按当前用户校验。 */
export interface DirectorModelSettings {
  id: number
  userId: number
  textServiceId: number
  imageServiceId: number
  videoServiceId: number
  audioServiceId: number
  textModel: string
  imageModel: string
  videoModel: string
  audioModel: string
}

export interface DirectorSettingsResponse {
  settings: DirectorModelSettings | null
  channelOnly?: boolean
}

export interface DirectorPipelineStep {
  key: string
  name: string
  total: number
  finished: number
  done: boolean
  /** 关联的异步 AI 任务是否执行中（后端任务锁状态） */
  running?: boolean
  /** 关联任务最近一次失败原因 */
  taskError?: string
}

export interface DirectorEpisodePipeline {
  episode: DirectorEpisode
  steps: DirectorPipelineStep[]
}

// ----------------------------------------------------------------------------
// 表单与查询参数
// ----------------------------------------------------------------------------

export interface ProjectListParams {
  category?: string
  status?: string
  keyword?: string
  userId?: number // 管理员归属过滤：缺省=自己，0=全部，N=指定用户
  p?: number
  page_size?: number
}

export interface EpisodeListParams {
  projectId: number
  p?: number
  page_size?: number
}

export interface ProjectFormData {
  id?: number
  title: string
  category: DirectorCategory
  description: string
  genre: string
  style: string
  totalEpisodes: number
  thumbnail: string
  tags: string
}
