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

import { CHANNEL_TYPE_OPTIONS } from '../constants'
import { channelSchema } from '../types'
import {
  CHANNEL_FORM_DEFAULT_VALUES,
  channelFormSchema,
  needsNewProviderKey,
  switchSandAIChannel,
  transformChannelToFormDefaults,
  transformFormDataToCreatePayload,
  transformFormDataToUpdatePayload,
} from './channel-form'

const baseUrl = 'https://api.sandai.cn/compatible/ark/api/v3'
const model = 'magi-2-5'

test('Sand AI is selectable next to Turbo and creates a single 1080p video Key route', () => {
  const index = CHANNEL_TYPE_OPTIONS.findIndex((item) => item.value === 63)
  assert.deepEqual(CHANNEL_TYPE_OPTIONS[index + 1], {
    value: 64,
    label: 'Sand AI (MAGI-2.5)',
  })
  const selected = switchSandAIChannel(CHANNEL_FORM_DEFAULT_VALUES, 64)
  const form = channelFormSchema.parse({
    ...selected,
    name: 'Sand AI',
    key: 'fixture',
  })
  const { mode, channel } = transformFormDataToCreatePayload(form)
  assert.equal(mode, 'single')
  assert.equal(channel.type, 64)
  assert.equal(channel.base_url, baseUrl)
  assert.equal(channel.models, model)
  assert.equal(channel.test_model, model)
  assert.ok(channel.model_mapping && channel.setting && channel.settings)
  assert.deepEqual(JSON.parse(channel.model_mapping), { [model]: model })
  const settings = JSON.parse(channel.setting)
  assert.deepEqual(settings.model_route_configs, {
    [model]: { priority: 50, supports_4k: false },
  })
  assert.deepEqual(settings.resolution_blacklist[model], ['4k'])
  assert.equal(JSON.parse(channel.settings).asset_upload_protocol, undefined)
})

test('upgrading official Sand AI via Ark drops unrelated models and asset credentials', () => {
  const legacy = {
    ...CHANNEL_FORM_DEFAULT_VALUES,
    name: 'existing',
    type: 59,
    base_url: 'https://api.sandai.cn/compatible/ark/',
    models: 'magi-2-5,seedream',
    test_model: 'seedream',
    model_mapping: '{"seedream":"another-endpoint"}',
    model_route_configs: { [model]: { priority: 23, supports_4k: true } },
    settings:
      '{"asset_upload_protocol":"ark_official","asset_ak":"old","asset_sk":"old"}',
    header_override: '{"Authorization":"old"}',
    key: 'same-provider',
  }
  assert.equal(needsNewProviderKey(legacy, 64), false)
  const form = switchSandAIChannel(legacy, 64)
  assert.equal(form.key, 'same-provider')
  const payload = transformFormDataToUpdatePayload({ ...form, key: '' }, 83)
  assert.equal(payload.key, undefined)
  assert.equal(payload.base_url, baseUrl)
  assert.equal(payload.models, model)
  assert.equal(payload.test_model, model)
  assert.equal(payload.header_override, '')
  assert.ok(payload.model_mapping && payload.settings)
  assert.deepEqual(JSON.parse(payload.model_mapping), { [model]: model })
  assert.doesNotMatch(payload.settings, /asset_/)
  const saved = channelSchema.parse({
    ...payload,
    other: '',
    key: '',
    status: 1,
    created_time: 1,
    test_time: 0,
    response_time: 0,
    balance_updated_time: 0,
  })
  const reopened = transformChannelToFormDefaults(saved)
  assert.equal(reopened.base_url, baseUrl)
  assert.deepEqual(reopened.model_route_configs, {
    [model]: { priority: 23, supports_4k: false },
  })
})

test('provider changes in either direction cannot silently inherit a key', () => {
  for (const base_url of [
    'https://ark.cn-beijing.volces.com/api/v3',
    'https://api.sandai.cn.example.org/compatible/ark',
    'http://api.sandai.cn/compatible/ark',
  ]) {
    const ark = {
      ...CHANNEL_FORM_DEFAULT_VALUES,
      type: 59,
      key: 'old',
      base_url,
    }
    assert.equal(needsNewProviderKey(ark, 64), true)
    const sand = switchSandAIChannel(ark, 64)
    assert.equal(sand.key, '')
    assert.equal(needsNewProviderKey(sand, 59), true)
    const back = switchSandAIChannel({ ...sand, key: 'new' }, 59)
    assert.equal(back.key, '')
    assert.equal(back.base_url, '')
    assert.equal(back.models, '')
  }
})
