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
import assert from 'node:assert/strict'
import { test } from 'node:test'

import { classifyModelKind } from '@/features/channels/lib/channel-utils'
import { api } from '@/lib/api'

import { submitVideoTask } from '../api'
import { DEFAULT_VIDEO_CONFIG } from '../constants'
import { buildSubmitPayload } from '../hooks/use-video-handler'
import { getModelType, selectVideoModel } from './model-type'

test('MAGI-2.5 opens the video composer and matches the video channel filter', () => {
  assert.equal(getModelType('magi-2-5'), 'video')
  assert.equal(classifyModelKind('magi-2-5'), 'video')
  assert.equal(getModelType('magic-2-5'), 'chat')
  assert.equal(classifyModelKind('magic-2-5'), 'llm')
})

test('MAGI text-to-video posts an Ark task with 1080p and a required ratio', async () => {
  const config = selectVideoModel(
    { ...DEFAULT_VIDEO_CONFIG, group: 'test', channelId: 42 },
    'magi-2-5'
  )
  assert.equal(config.mode, 'text_to_video')
  assert.equal(config.resolution, '1080P')
  const originalAdapter = api.defaults.adapter
  api.defaults.adapter = async (request) => {
    assert.equal(request.url, '/pg/video/generations')
    assert.equal(request.method, 'post')
    assert.deepEqual(JSON.parse(request.data), {
      model: 'magi-2-5',
      content: [{ type: 'text', text: 'A cat watches the rain' }],
      generate_audio: true,
      duration: 5,
      resolution: '1080p',
      ratio: 'adaptive',
      watermark: false,
      group: 'test',
      channel_id: 42,
    })
    return {
      data: { id: '987654321' },
      status: 200,
      statusText: 'OK',
      headers: {},
      config: request,
    }
  }
  try {
    const payload = buildSubmitPayload(config, 'A cat watches the rain')
    assert.equal((await submitVideoTask(payload)).id, '987654321')
  } finally {
    api.defaults.adapter = originalAdapter
  }
})

test('MAGI preserves media, explicit ratios and valid durations when switching models', () => {
  const config = selectVideoModel(
    {
      ...DEFAULT_VIDEO_CONFIG,
      ratio: '16:9',
      duration: 30,
      mediaItems: [{ type: 'video', name: 'ref', url: 'asset://123' }],
    },
    'magi-2-5'
  )
  const payload = buildSubmitPayload(config, '')
  assert.equal(payload.duration, 30)
  assert.equal(payload.ratio, '16:9')
  assert.deepEqual(payload.content, [
    {
      type: 'video_url',
      video_url: { url: 'asset://123' },
      role: 'reference_video',
    },
  ])
})

test('MAGI handles stale duration settings without changing other Ark defaults', () => {
  const stale = { ...DEFAULT_VIDEO_CONFIG, duration: 60 }
  assert.equal(selectVideoModel(stale, 'magi-2-5').duration, 5)
  const ark = selectVideoModel(DEFAULT_VIDEO_CONFIG, 'seedance-2-5')
  const payload = buildSubmitPayload(ark, 'A cat')
  assert.equal(ark.mode, 'reference')
  assert.equal(payload.resolution, '720p')
  assert.equal(payload.ratio, undefined)
})
