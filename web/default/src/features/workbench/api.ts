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
import { isAxiosError } from 'axios'
import { t } from 'i18next'
import { toast } from 'sonner'

import type { WorkbenchScene } from '@/features/director/types'
import { decodeModelRef } from '@/features/model-services/api'
import { api } from '@/lib/api'
import { operationRequestId } from '@/lib/operation-client'
import { useAuthStore } from '@/stores/auth-store'
import { useUnifiedAssets } from '@/stores/system-config-store'

import {
  TRY_ON_GENERATIONS_ENDPOINT,
  WORKBENCH_MAX_GENERATION_COUNT,
} from './constants'
import { saveWorkbenchImages } from './lib/save-to-library'

export interface TryOnGenerationBody {
  model: string
  prompt: string
  size: string
  n: number
  watermark: boolean
  /** Flat reference list; the prompt carries the index→role map. */
  image?: string | string[]
}

export interface TryOnGenerationResultItem {
  url?: string
  b64_json?: string
}

export interface TryOnGenerationResponse {
  assetId?: number
  orderId?: string
  taskId?: string
  created?: number
  data?: TryOnGenerationResultItem[]
  error?: { message?: string; code?: string }
}

type SetMode = 'model' | 'product' | 'detail' | 'food' | 'packaging'
type PendingImageBatch = {
  userId: number
  slot: string
  key: string
  index: number
  count: number
}

// 对应 modelclient.ChannelServiceID。个人服务和旧积分订单不走受管渠道的任务回放。
const CHANNEL_SERVICE_ID = 2147483647
const pendingBatches = new Map<string, string>()

/** 按本人、入口及完整计划找回未确认批次。逐项摘要，避免一次拼接多组大图。 */
async function pendingImageBatch(
  requests: TryOnGenerationBody[],
  scene?: WorkbenchScene,
  setMode?: SetMode
): Promise<PendingImageBatch | undefined> {
  const userId = useAuthStore.getState().auth.user?.id
  if (
    !userId ||
    !requests.every(
      (item) => decodeModelRef(item.model)?.serviceId === CHANNEL_SERVICE_ID
    )
  ) {
    return
  }

  let digest = JSON.stringify([userId, scene, setMode])
  for (const request of requests) {
    const input = JSON.stringify([digest, request])
    if (crypto.subtle) {
      const bytes = new TextEncoder().encode(input)
      const hash = await crypto.subtle.digest('SHA-256', bytes)
      digest = [...new Uint8Array(hash)].join('.')
    } else {
      // 局域网 HTTP 无 Web Crypto 时，仅用指纹定位本页重试。服务端仍校验完整请求。
      let a = 0
      let b = 0
      for (let i = 0; i < input.length; i++) {
        a = Math.imul(a ^ input.charCodeAt(i), 16777619)
        b = Math.imul(b ^ input.charCodeAt(i), 1597334677)
      }
      digest = `${input.length}.${a}.${b}`
    }
  }
  const slot = `workbench:pending:${digest}`
  let key = pendingBatches.get(slot)
  try {
    key ||= sessionStorage.getItem(slot) || operationRequestId()
    sessionStorage.setItem(slot, key)
  } catch {
    // 禁用存储时仍允许在当前页面重试，绝不保存图片或提示词。
    key ||= operationRequestId()
  }
  pendingBatches.set(slot, key)
  const count = requests.reduce((sum, item) => sum + item.n, 0)
  return { userId, slot, key, index: 0, count }
}

/** 整批成功或明确拒绝才释放，迟到的响应不能清掉下一批的任务号。 */
function finishImageBatch(batch: PendingImageBatch): void {
  if (pendingBatches.get(batch.slot) !== batch.key) return
  pendingBatches.delete(batch.slot)
  try {
    if (sessionStorage.getItem(batch.slot) === batch.key) {
      sessionStorage.removeItem(batch.slot)
    }
  } catch {
    // 浏览器存储不可用时只清理内存。
  }
}

/** 网络中断或受理结果待核对时，引导用户用原参数找回任务。 */
function unconfirmedImage(taskId?: string): Error {
  const message = t(
    'Result unconfirmed. Retry with the same settings in this tab to recover the original task.'
  )
  return new Error(taskId ? `${message} #${taskId}` : message)
}

/**
 * Session-authenticated image generation, same OpenAI-compatible body an
 * external caller sends to /v1/images/generations. Failures come back as
 * `{ error: { message } }`, so the caller surfaces the message itself.
 *
 * `body.model` 携带 `serviceId::modelName` 复合引用：多个服务可能提供同名模型，
 * 这里拆出 serviceId 一并提交，确保后端使用前端选中的那个服务的 Base URL 与
 * API Key，不会按模型名跨服务匹配。
 */
export async function generateTryOnImages(
  body: TryOnGenerationBody,
  signal?: AbortSignal,
  scene?: WorkbenchScene,
  batch?: PendingImageBatch
): Promise<TryOnGenerationResponse> {
  if (body.model.startsWith('points:')) return pointImage(body, signal, scene)
  const ref = decodeModelRef(body.model)
  const payload = ref
    ? { ...body, model: ref.model, serviceId: ref.serviceId }
    : body
  const path = scene
    ? `/pg/workbench/${scene}/generations`
    : TRY_ON_GENERATIONS_ENDPOINT
  // 断线后从首张回放，序号确保同一批次内的同款图片仍是不同任务。
  batch ??= await pendingImageBatch([body], scene)
  if (batch && batch.userId !== useAuthStore.getState().auth.user?.id) {
    throw new Error(t('Session expired!'))
  }
  const key = batch ? `${batch.key}-${++batch.index}` : operationRequestId()
  const res = await api
    .post<TryOnGenerationResponse>(path, payload, {
      signal,
      headers: { 'X-Operation': '1', 'Idempotency-Key': key },
      skipErrorHandler: true,
    })
    .catch((error: unknown) => {
      if (batch && isAxiosError<TryOnGenerationResponse>(error)) {
        const response = error.response
        const code = response?.data?.error?.code
        // request_failed 包含已明确退费的 502。超时、受理未知及待核对必须保留原键。
        if (code === 'request_failed') {
          finishImageBatch(batch)
        } else if (
          !response ||
          response.status === 408 ||
          response.status >= 500 ||
          code === 'acceptance_unknown' ||
          code === 'pending_review' ||
          code === 'task_pending'
        ) {
          throw unconfirmedImage(response?.headers['x-task-id'])
        } else if ([400, 402, 409, 422, 429].includes(response.status)) {
          finishImageBatch(batch)
        }
      }
      throw error
    })
    .finally(() => {
      if (typeof window !== 'undefined') {
        window.dispatchEvent(new Event('canvas-balance-changed'))
      }
    })
  if (res.status === 202 && batch) {
    throw unconfirmedImage(res.headers['x-task-id'])
  }
  if (res.status === 202 && res.headers['x-task-id']) {
    throw new Error(
      `${t('Check your orders before submitting again.')} #${res.headers['x-task-id']}`
    )
  }
  if (batch) {
    const images = res.data?.data
    if (
      !Array.isArray(images) ||
      images.length !== 1 ||
      !(images[0]?.url || images[0]?.b64_json)
    ) {
      throw unconfirmedImage(res.headers['x-task-id'])
    }
    if (batch.index === batch.count) finishImageBatch(batch)
  }
  if (scene && res.headers['x-asset-archive'] === 'failed') {
    const storageFull =
      res.headers['x-asset-archive-reason'] === 'storage_limit'
    toast.warning(
      storageFull
        ? t(
            'Your image is ready, but cloud storage is full. Save it locally to avoid paying for another generation.'
          )
        : t(
            'Generation completed, but archiving failed. Save your result and do not generate again.'
          ),
      { id: 'workbench-archive-failed', duration: 10000 }
    )
  }
  // 仅接受本站归档响应头，模型返回的同名字段不能作为本人素材编号。
  const id = Number(res.headers['x-asset-ids'])
  const assetId = scene && Number.isSafeInteger(id) && id > 0 ? id : undefined
  // 共享库回放只认本站响应头上的任务号，禁止上游正文冒充原任务。
  const taskId = batch ? res.headers['x-task-id'] : undefined
  return { ...res.data, assetId, taskId, orderId: undefined }
}

type ImageReady = (
  url: string,
  request: TryOnGenerationBody,
  orderId?: string,
  assetId?: number,
  taskId?: string
) => void

/** 整批固定归档方式，避免状态刷新导致报价与提交使用不同路径，或同一成片两端重复登记。 */
export async function generateWorkbenchBatch(
  scene: WorkbenchScene,
  title: string,
  requests: TryOnGenerationBody[],
  onImage: ImageReady,
  signal?: AbortSignal,
  setMode?: SetMode,
  onArchived?: (ids: number[]) => void
): Promise<void> {
  const userId = useAuthStore.getState().auth.user?.id
  const unified = useUnifiedAssets.getState()
  const inputs = new Set<string>()
  const results: { url: string; taskId?: string }[] = []
  try {
    await generateImageBatch(
      requests,
      (url, request, orderId, assetId, taskId) => {
        if (!unified) results.push({ url, taskId })
        // 仅保存新上传原图。历史素材和套图追加的生成参考无需再次登记。
        if (request.image) {
          for (const src of [request.image].flat()) {
            if (src.startsWith('data:image/')) inputs.add(src)
          }
        }
        onImage(url, request, orderId, assetId)
      },
      signal,
      setMode,
      unified ? scene : undefined
    )
  } finally {
    if (userId && (inputs.size || results.length)) {
      void saveWorkbenchImages({
        userId,
        scene,
        title,
        unified,
        inputs,
        results,
        onArchived,
      })
    }
  }
}

/** 逐张请求并立即交付结果；失败即停止，不重试，避免额外计费。 */
export async function generateImageBatch(
  requests: TryOnGenerationBody[],
  onImage: ImageReady,
  signal?: AbortSignal,
  setMode?: SetMode,
  scene?: WorkbenchScene
): Promise<void> {
  // 发起任何计费请求前校验完整计划，保留工作台原有单项张数上限。
  if (
    requests.length === 0 ||
    requests.some(
      (request) =>
        !Number.isInteger(request.n) ||
        request.n < 1 ||
        request.n > WORKBENCH_MAX_GENERATION_COUNT
    )
  ) {
    throw new Error(t('Generation failed, please retry'))
  }

  // 同一套图可能包含多个输出比例。先校验整批规格，避免部分扣费后才发现不匹配。
  const mismatch = requests.find(
    (r) => r.model.startsWith('points:') && r.model.split(':')[2] !== r.size
  )
  if (mismatch) {
    throw new Error(
      `${t('Choose a points model matching the image size.')} ${mismatch.size}`
    )
  }

  // 首张成片作为本次套图固定的视觉锚点，不逐张替换，以免累积偏差。
  const batch = await pendingImageBatch(requests, scene, setMode)
  let setReference: string | undefined
  for (const request of requests) {
    for (let index = 0; index < request.n; index++) {
      const body = { ...request, n: 1 }
      if (setMode && setReference) {
        const images: string[] = []
        if (Array.isArray(request.image)) images.push(...request.image)
        else if (request.image) images.push(request.image)
        images.push(setReference)
        body.image = images
        let referenceRole = `Image ${images.length} is the first finished photograph of this same set, supplied as the fixed visual continuity reference, not a new subject or a layout template. Keep the original source images authoritative for identity and factual details; never propagate mistakes from the generated reference.`
        let continuity =
          'Continue the same product photo shoot: match product identity, true colors, materials and photographic treatment. Reuse the established background, surfaces, props and lighting for scene-enabled images, honoring any uploaded shared scene. The current required purpose, scene/copy policy and prohibitions always take priority: white-background images must stay uniform #FFFFFF without scene or text, scene-disabled images must not inherit scenery, and detail images must remain close-ups. Do not copy the reference headline, claims, framing or image purpose. If the reference has no usage environment, follow the shared scene instructions instead.'
        if (setMode === 'model') {
          continuity =
            'Continue the exact same photo shoot: match this finished reference in person identity, the specific outfit and accessories, physical background, fixed props, lighting, colors, photographic style and framing scale. Do not choose another outfit or scene. Change only the requested pose, expression and body view; do not duplicate its pose or override the current view. Preserve the uploaded shared scene and explicit whole-set requirements.'
        } else if (setMode === 'food') {
          referenceRole = `Image ${images.length} is the first finished food image, a fixed style reference ONLY. Current original dish photographs remain authoritative; never propagate generated mistakes.`
          continuity =
            'Match lighting, palette, background treatment and applicable typography hierarchy. Do not copy the first dish, ingredients, portion, container branding, text or prices. The current dish or confirmed meal composition and current text policy always take priority. Recompose for the current aspect ratio without mechanical cropping; preserve original dish angles and visible facts.'
        } else if (setMode === 'packaging') {
          referenceRole = `Image ${images.length} is the first finished packaging image, a fixed visual style reference ONLY. The selected original master and current SKU or material instructions remain authoritative; never propagate generated mistakes.`
          continuity =
            'Match light, scale, viewing angle and graphic hierarchy. Preserve the selected master form and layout. Current material and surface effects override the anchor material; current SKU name, colors and product identity override the anchor SKU. Never copy another SKU text, ingredients, claims or internal product. Return only the current variant.'
        } else if (setMode === 'detail') {
          referenceRole = `Image ${images.length} is the first finished detail-page segment, supplied as the fixed visual continuity reference. Original product sources remain authoritative for identity and verified facts; never propagate mistakes from this generated reference.`
          continuity =
            'Continue this same editorial detail-page sequence: match the established palette, light direction, background materials, typography hierarchy and horizontal margins. Environmental backgrounds are allowed for every module. If the first segment is a tight close-up, extend its palette, material and light into a suitable environment rather than enlarging it into a fake scene. Preserve shared visual requirements, use current-module references for composition, and prioritize the current module over copying the first segment. Do not duplicate its headline, labels, claims, people, framing or content; adapt the layout to the current task. Use compatible edge tones for vertical assembly without an outer card frame.'
        }
        body.prompt = [
          request.prompt,
          referenceRole,
          continuity,
          setMode === 'detail'
            ? 'Return only the current finished segment, not a multi-page contact sheet or a copy of the continuity reference. Relevant detail insets within this segment are allowed.'
            : 'Return only the single requested image, not a collage or a copy of the continuity reference.',
        ].join('\n')
      }
      let response: TryOnGenerationResponse
      try {
        response = await generateTryOnImages(body, signal, scene, batch)
      } catch (error) {
        if (
          isAxiosError<TryOnGenerationResponse & { message?: string }>(error)
        ) {
          const message =
            error.response?.data?.error?.message ||
            error.response?.data?.message
          if (typeof message === 'string' && message.trim()) {
            throw new Error(message)
          }
        }
        throw error
      }
      if (response.error?.message) throw new Error(response.error.message)
      const urls = (response.data ?? [])
        .map(
          (item) =>
            item.url ||
            (item.b64_json ? `data:image/png;base64,${item.b64_json}` : '')
        )
        .filter(Boolean)
      if (urls.length === 0) {
        throw new Error(t('The model returned no images'))
      }
      if (urls.length !== 1) {
        throw new Error(
          t('The model must return exactly one image per request')
        )
      }
      if (setMode && !setReference) {
        setReference =
          response.orderId && request.model.startsWith('points:')
            ? `order://${response.orderId}`
            : urls[0]
      }
      // 只有本地积分订单提供可复查的编号，个人服务返回的扩展字段不能用于查询。
      onImage(
        urls[0],
        request,
        request.model.startsWith('points:') ? response.orderId : undefined,
        response.assetId,
        response.taskId
      )
    }
  }
}

// A confirmed image is a durable order. Polling never issues a second model request.
async function pointImage(
  body: TryOnGenerationBody,
  signal?: AbortSignal,
  scene?: WorkbenchScene
): Promise<TryOnGenerationResponse> {
  const req = {
    Business: 'workbench',
    Mode: 'points',
    Code: body.model.split(':')[1],
    Size: body.size,
    Quantity: 1,
    Images: body.image ? [body.image].flat() : [],
    Prompt: body.prompt,
    RequestID: crypto.randomUUID(),
  }
  const opts = {
    headers: { 'X-Operation': '1' },
    signal,
    skipBusinessError: true,
  }
  const base = scene ? `/api/billing/workbench/${scene}` : '/api/billing'
  const { data: q } = await api.post(`${base}/quote`, req, opts)
  if (!q.success) throw new Error(q.message)
  if (
    !window.confirm(
      [
        t('Confirm platform points'),
        req.Code,
        q.data.Model,
        q.data.Spec,
        `${t('Quoted points')} ${q.data.Points}`,
      ].join('\n')
    )
  ) {
    throw new Error(t('Cancelled'))
  }
  const { data: r } = await api.post(
    `${base}/submit`,
    { ...req, Quote: q.data.Quote },
    opts
  )
  if (!r.success) throw new Error(r.message)
  for (let i = 0; i < 90; i++) {
    await new Promise((resolve) => setTimeout(resolve, 1500))
    const { data } = await api.get('/api/billing/orders', {
      params: { id: r.data.ID },
      signal,
    })
    const order = data.data?.Rows?.[0]
    if (order?.Status === 'settled' && order.Results?.[0]) {
      return { orderId: r.data.ID, data: [{ url: order.Results[0] }] }
    }
    if (order?.Status === 'refunded') throw new Error(t('Order refunded'))
    if (!order || ['settled', 'review', 'unknown'].includes(order.Status)) break
  }
  throw new Error(
    `${t('Check your orders before submitting again.')} #${r.data.ID}`
  )
}
