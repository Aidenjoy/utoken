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
  getModelCategory,
  isMagiVideoModel,
  type ModelCategory,
} from '@/lib/model-category'

import { DEFAULT_VIDEO_CONFIG, SMART_VIDEO_DURATION } from '../constants'
import type { VideoConfig } from '../types'

// The three playground pages: chat (text), image and video.
export type PlaygroundMode = 'chat' | 'video' | 'image'

const CATEGORY_TO_MODE: Record<ModelCategory, PlaygroundMode> = {
  text: 'chat',
  image: 'image',
  video: 'video',
}

export function getModelType(modelName: string): PlaygroundMode {
  return CATEGORY_TO_MODE[getModelCategory(modelName)]
}

// Video settings are shared across models. Sand AI only accepts 1080p and
// supports a plain prompt without any reference media.
export function selectVideoModel(
  config: VideoConfig,
  model: string
): VideoConfig {
  if (!isMagiVideoModel(model)) return { ...config, model }
  const next: VideoConfig = { ...config, model, resolution: '1080P' }
  if (config.images.length === 0 && config.mediaItems.length === 0) {
    next.mode = 'text_to_video'
  }
  if (
    config.duration !== SMART_VIDEO_DURATION &&
    (!Number.isInteger(config.duration) ||
      config.duration < 4 ||
      config.duration > 30)
  ) {
    next.duration = DEFAULT_VIDEO_CONFIG.duration
  }
  return next
}
