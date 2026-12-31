import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { isMagiVideoModel } from '@/lib/model-category'

import {
  cancelVideoTask,
  fetchVideoTask,
  submitVideoTask,
  uploadFile,
} from '../api'
import {
  AUDIO_MAX_DURATION,
  VIDEO_MAX_DURATION,
  VIDEO_POLL_INTERVAL_MS,
} from '../constants'
import {
  loadVideoTasks,
  migrateLegacyVideoTasks,
  saveVideoTasks,
} from '../lib/storage/video-storage'
import type {
  ArkContentItem,
  MediaItem,
  VideoConfig,
  VideoSubmitRequest,
  VideoTask,
  VideoTaskResponse,
} from '../types'

function mapStatus(status: string): VideoTask['status'] {
  switch (status?.toLowerCase()) {
    case 'queued':
    case 'submitted':
      return 'queued'
    case 'in_progress':
    case 'running':
      return 'in_progress'
    case 'completed':
    case 'success':
    case 'succeeded':
      return 'completed'
    case 'failed':
    case 'failure':
      return 'failed'
    case 'cancelled':
      return 'cancelled'
    default:
      return 'in_progress'
  }
}

/**
 * 400/404 task_not_exist：任务属于其他账号或已被清理，属确定性终态，
 * 继续轮询只会造成 UI 永久卡死；与网络抖动/发版重启等临时错误必须区分。
 */
function isTaskUnreachableError(error: unknown): boolean {
  const status = (error as { response?: { status?: number } })?.response?.status
  if (status === 404 || status === 400) return true
  const message = error instanceof Error ? error.message : String(error)
  return (
    message.includes('task_not_exist') || message.includes('task not found')
  )
}

/**
 * Get media duration (seconds) by loading metadata in a temporary element.
 */
function getMediaDuration(
  url: string,
  type: 'video' | 'audio'
): Promise<number> {
  return new Promise((resolve, reject) => {
    const el =
      type === 'video'
        ? document.createElement('video')
        : document.createElement('audio')
    el.preload = 'metadata'
    el.onloadedmetadata = () => {
      const dur = el.duration
      if (isNaN(dur) || !isFinite(dur)) {
        reject(new Error('Could not determine media duration'))
      } else {
        resolve(dur)
      }
    }
    el.onerror = () => reject(new Error('Failed to load media metadata'))
    el.src = url
  })
}

/**
 * Generate a UUID, falling back to Math.random for non-secure contexts (HTTP).
 * crypto.randomUUID() is only available in secure contexts (HTTPS or localhost).
 */
function generateUUID(): string {
  if (
    typeof crypto !== 'undefined' &&
    typeof crypto.randomUUID === 'function'
  ) {
    return crypto.randomUUID()
  }
  return 'xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx'.replaceAll(/[xy]/g, (c) => {
    const r = (Math.random() * 16) | 0
    const v = c === 'x' ? r : (r & 0x3) | 0x8
    return v.toString(16)
  })
}

// Build the Volcano Ark official-protocol request body
// ({base}/api/v3/contents/generations/tasks) so the gateway can pass it
// through to upstream unchanged.
export function buildSubmitPayload(
  config: VideoConfig,
  prompt: string
): VideoSubmitRequest {
  const magi = isMagiVideoModel(config.model)
  const content: ArkContentItem[] = []
  if (!magi || prompt.trim()) content.push({ type: 'text', text: prompt })

  if (config.mode === 'first_last_frame' || config.mode === 'first_frame') {
    // First/last frame and first frame modes: images are TOS URLs or base64 strings
    config.images.forEach((url, index) => {
      const role =
        config.mode === 'first_last_frame' && index > 0
          ? 'last_frame'
          : 'first_frame'
      content.push({ type: 'image_url', image_url: { url }, role })
    })
  } else if (config.mode === 'reference') {
    // Reference mode: images, videos and audio uploaded to TOS
    for (const item of config.mediaItems) {
      const url = item.remoteUrl || item.url
      if (!url) {
        continue
      }
      if (item.type === 'image') {
        content.push({
          type: 'image_url',
          image_url: { url },
          role: 'reference_image',
        })
      } else if (item.type === 'video') {
        content.push({
          type: 'video_url',
          video_url: { url },
          role: 'reference_video',
        })
      } else if (item.type === 'audio') {
        content.push({
          type: 'audio_url',
          audio_url: { url },
          role: 'reference_audio',
        })
      }
    }
  }
  // text_to_video: no media content needed

  // Ark 视频编辑任务（含参考视频）输出比例跟随输入视频，显式 ratio 不能发送；
  // duration 由用户在时长选择器中决定：「智能时长」(-1) 表示跟随输入视频。
  const hasReferenceVideo =
    config.mode === 'reference' &&
    config.mediaItems.some(
      (item) => item.type === 'video' && Boolean(item.remoteUrl || item.url)
    )

  const payload: VideoSubmitRequest = {
    model: config.model,
    content,
    generate_audio: config.audio,
    duration: config.duration,
    // Volcano Ark resolution enum is lowercase (480p/720p/1080p/4k)
    resolution: config.resolution.toLowerCase(),
    // Ark stamps a watermark onto generated videos unless watermark is
    // explicitly false, so it is always sent: the playground offers no toggle.
    watermark: false,
    group: config.group,
    // 渠道选择器：0=自动不传，走优先级选路；>0 后端锁定到该渠道。
    channel_id: config.channelId > 0 ? config.channelId : undefined,
  }
  // Sand AI requires a ratio even for smart sizing and reference videos.
  if (magi) {
    payload.ratio = config.ratio === 'smart' ? 'adaptive' : config.ratio
  } else if (config.ratio !== 'smart' && !hasReferenceVideo) {
    payload.ratio = config.ratio
  }

  return payload
}

export function useVideoHandler(config: VideoConfig) {
  const { t } = useTranslation()
  const [videoTasks, setVideoTasks] = useState<VideoTask[]>([])
  const [isGenerating, setIsGenerating] = useState(false)
  // The selected model can change while an earlier task is still polling.
  const [isMagiTask, setIsMagiTask] = useState(false)
  // Track upload progress: { [localUrl]: percent }
  const [uploadProgress, setUploadProgress] = useState<Record<string, number>>(
    {}
  )
  const pollTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const activeTaskIdRef = useRef<string | null>(null)
  const pollErrorCountRef = useRef(0)
  // A shared ID that groups all files uploaded for the same video task.
  // Used as the TOS folder name so all resources for one video are in one place.
  const batchIdRef = useRef<string>(generateUUID())

  // Load tasks from storage on mount and resume polling for active tasks
  useEffect(() => {
    // Clean up the legacy non-user-scoped key so stale tasks from a previous
    // account do not leak into the current session.
    migrateLegacyVideoTasks()

    const tasks = loadVideoTasks()
    setVideoTasks(tasks)
    // Resume polling for any task that was still in progress
    const activeTask = tasks.find(
      (t) => t.status === 'queued' || t.status === 'in_progress'
    )
    if (activeTask) {
      setIsMagiTask(isMagiVideoModel(activeTask.model))
      setIsGenerating(true)
      activeTaskIdRef.current = activeTask.taskId
      pollErrorCountRef.current = 0
      pollTimerRef.current = setTimeout(() => {
        pollTask(activeTask.taskId)
      }, VIDEO_POLL_INTERVAL_MS)
    }
    // 自愈历史遗留的「轮询放弃」失败卡（如发版重启期间被误判失败）：
    // 后端可能早已完成，回源核对一次即可把视频补回卡片。
    for (const task of tasks
      .filter((t) => t.status === 'failed' && !t.videoUrl)
      .slice(-3)) {
      void reconcileTask(task.taskId)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // Persist tasks to storage whenever they change
  const persistTasks = useCallback((tasks: VideoTask[]) => {
    saveVideoTasks(tasks)
  }, [])

  const updateTask = useCallback(
    (taskId: string, updater: (task: VideoTask) => VideoTask) => {
      setVideoTasks((prev) => {
        const next = prev.map((t) => (t.taskId === taskId ? updater(t) : t))
        persistTasks(next)
        return next
      })
    },
    [persistTasks]
  )

  const pollTask = useCallback(
    async (taskId: string) => {
      try {
        const resp: VideoTaskResponse = await fetchVideoTask(taskId)

        // If the task was cancelled while we were waiting for the response, stop polling
        if (activeTaskIdRef.current !== taskId) {
          console.log('[VideoTask] task was cancelled during poll, stopping')
          return
        }

        // Reset error counter on successful response
        pollErrorCountRef.current = 0

        // eslint-disable-next-line no-console
        console.log('[VideoTask] poll response for', taskId, ':', resp)

        const status = mapStatus(resp.status)
        const videoUrl = resp.metadata?.url

        if (status === 'completed') {
          // eslint-disable-next-line no-console
          console.log('[VideoTask] task completed, videoUrl:', videoUrl)
          updateTask(taskId, (t) => ({
            ...t,
            status: 'completed',
            progress: 100,
            videoUrl: videoUrl ?? t.videoUrl,
            completedAt: resp.completed_at ?? Date.now(),
          }))
          setIsGenerating(false)
          activeTaskIdRef.current = null
          return
        }

        if (status === 'failed') {
          // eslint-disable-next-line no-console
          console.log('[VideoTask] task failed:', resp.error)
          // 上游没有给出原因时保持 undefined，卡片只显示「生成失败」标题，
          // 不再补一句无信息的 "Unknown error"。
          const failMsg = resp.error?.message
          updateTask(taskId, (t) => ({
            ...t,
            status: 'failed',
            progress: 100,
            error: failMsg,
            completedAt: Date.now(),
          }))
          setIsGenerating(false)
          activeTaskIdRef.current = null
          toast.error(t('Generation failed'), {
            description: failMsg,
          })
          return
        }

        // Still in progress - use ?? so 0 is a valid progress value
        updateTask(taskId, (t) => ({
          ...t,
          status,
          progress: resp.progress ?? t.progress,
        }))

        // Schedule next poll
        pollTimerRef.current = setTimeout(() => {
          pollTask(taskId)
        }, VIDEO_POLL_INTERVAL_MS)
      } catch (error) {
        // eslint-disable-next-line no-console
        console.warn('[VideoTask] poll error for', taskId, ':', error)

        // Don't schedule next poll if the task was cancelled
        if (activeTaskIdRef.current !== taskId) {
          return
        }

        // 任务不属于当前账号或已被清理：确定性终态，本地标失败并停止轮询。
        if (isTaskUnreachableError(error)) {
          updateTask(taskId, (t) => ({
            ...t,
            status: 'failed',
            progress: 100,
            error:
              t.error ||
              (error instanceof Error ? error.message : String(error)),
            completedAt: Date.now(),
          }))
          setIsGenerating(false)
          activeTaskIdRef.current = null
          pollErrorCountRef.current = 0
          return
        }

        // 会话失效：暂停轮询但保留在途状态，重新登录/回到页面后 mount 会恢复。
        const httpStatus = (error as { response?: { status?: number } })
          ?.response?.status
        if (httpStatus === 401 || httpStatus === 403) {
          setIsGenerating(false)
          activeTaskIdRef.current = null
          pollErrorCountRef.current = 0
          return
        }

        // 临时错误（网络抖动、发版重启、5xx）：指数退避重试且不改任务状态，
        // 服务端恢复后下一次轮询仍能收敛到真实终态，不再误判失败丢弃结果。
        pollErrorCountRef.current += 1
        const delay = Math.min(
          VIDEO_POLL_INTERVAL_MS * 2 ** Math.min(pollErrorCountRef.current, 4),
          30000
        )
        pollTimerRef.current = setTimeout(() => {
          pollTask(taskId)
        }, delay)
      }
    },
    [t, updateTask]
  )

  /**
   * 挂载时对「失败且无视频」的卡片回源核对一次：后端已完成则补回视频，
   * 仍在途则恢复轮询；不可达/临时错误保持原卡片，下次挂载再试。
   */
  const reconcileTask = useCallback(
    async (taskId: string) => {
      if (activeTaskIdRef.current === taskId) return
      try {
        const resp: VideoTaskResponse = await fetchVideoTask(taskId)
        if (activeTaskIdRef.current === taskId) return
        const status = mapStatus(resp.status)

        if (status === 'completed') {
          updateTask(taskId, (t) => ({
            ...t,
            status: 'completed',
            progress: 100,
            videoUrl: resp.metadata?.url ?? t.videoUrl,
            error: undefined,
            completedAt: resp.completed_at ?? Date.now(),
          }))
          return
        }

        if (status === 'queued' || status === 'in_progress') {
          updateTask(taskId, (t) => ({
            ...t,
            status,
            progress: resp.progress ?? t.progress,
            error: undefined,
          }))
          if (!activeTaskIdRef.current) {
            activeTaskIdRef.current = taskId
            setIsMagiTask(isMagiVideoModel(resp.model))
            setIsGenerating(true)
            pollErrorCountRef.current = 0
            pollTimerRef.current = setTimeout(() => {
              pollTask(taskId)
            }, VIDEO_POLL_INTERVAL_MS)
          }
          return
        }

        if (status === 'failed') {
          updateTask(taskId, (t) => ({
            ...t,
            error: resp.error?.message ?? t.error,
          }))
        }
      } catch {
        // 不可达或临时错误：保留本地卡片，下次挂载再核对。
      }
    },
    [pollTask, updateTask]
  )

  const submitVideo = useCallback(
    async (prompt: string): Promise<boolean> => {
      if (!config.model) {
        toast.error(t('Please select a model first'))
        return false
      }

      // Mode-specific validation
      if (config.mode === 'text_to_video') {
        // Text-to-video: prompt is required
        if (!prompt.trim()) {
          toast.error(t('Please enter a prompt'))
          return false
        }
      } else if (config.mode === 'reference') {
        // Reference mode: must have at least 1 image or video (not audio-only)
        const hasImageOrVideo = config.mediaItems.some(
          (item) => item.type === 'image' || item.type === 'video'
        )
        if (!hasImageOrVideo) {
          toast.error(t('Reference mode requires at least one image or video'))
          return false
        }
        // Ensure all media items are uploaded
        const pendingUploads = config.mediaItems.filter(
          (item) =>
            (item.type === 'image' ||
              item.type === 'video' ||
              item.type === 'audio') &&
            !item.remoteUrl
        )
        if (pendingUploads.length > 0) {
          toast.error(t('Please wait for all media uploads to complete'))
          return false
        }
      } else if (
        config.mode === 'first_last_frame' ||
        config.mode === 'first_frame'
      ) {
        // First/last frame and first frame modes: must have at least 1 image
        if (config.images.length === 0) {
          toast.error(t('Please upload at least one image'))
          return false
        }
      }

      // Check for ongoing uploads
      if (Object.keys(uploadProgress).length > 0) {
        toast.error(t('Please wait for all media uploads to complete'))
        return false
      }

      const payload = buildSubmitPayload(config, prompt)

      // Log the submit payload for debugging (truncate media URLs)
      const logPayload = {
        ...payload,
        content: payload.content.map((item) => {
          const truncated = { ...item }
          for (const key of ['image_url', 'video_url', 'audio_url'] as const) {
            const media = truncated[key]
            if (media && media.url.length > 100) {
              truncated[key] = {
                url: `${media.url.substring(0, 80)}...(truncated)`,
              }
            }
          }
          return truncated
        }),
      }
      // eslint-disable-next-line no-console
      console.log('[VideoTask] Submit payload:', logPayload)

      try {
        setIsMagiTask(isMagiVideoModel(payload.model))
        setIsGenerating(true)
        const resp = await submitVideoTask(payload)

        // eslint-disable-next-line no-console
        console.log('[VideoTask] Submit response:', resp)

        const taskId = resp.id || resp.task_id || ''
        if (!taskId) {
          toast.error(t('Failed to submit video task'))
          setIsGenerating(false)
          return false
        }

        const newTask: VideoTask = {
          taskId,
          status: 'queued',
          progress: 0,
          model: config.model,
          prompt,
          images: config.mode === 'first_last_frame' ? config.images : [],
          createdAt: Date.now(),
        }

        setVideoTasks((prev) => {
          const next = [...prev, newTask]
          persistTasks(next)
          return next
        })

        activeTaskIdRef.current = taskId
        pollErrorCountRef.current = 0

        // Regenerate batch ID for the next video task
        batchIdRef.current = generateUUID()

        // Start polling after a short delay
        pollTimerRef.current = setTimeout(() => {
          pollTask(taskId)
        }, VIDEO_POLL_INTERVAL_MS)
        return true
      } catch (error: unknown) {
        setIsGenerating(false)
        // Extract the actual error message from the backend response.
        // Axios errors have response.data.message; fall back to the
        // generic Error.message for network errors.
        const axiosErr = error as {
          response?: { data?: { message?: string } }
        }
        const message =
          axiosErr?.response?.data?.message ||
          (error instanceof Error ? error.message : String(error))
        toast.error(t('Failed to submit video task'), {
          description: message,
        })
        return false
      }
    },
    [config, t, pollTask, persistTasks, uploadProgress]
  )

  // 取消必须是服务端动作：只清本地计时器时，网关后台轮询仍会在上游成功后结算预扣，
  // 于是出现「界面已取消、任务日志已成功、费用照扣」。服务端把任务 CAS 到 CANCELLED
  // 并全额退还预扣，这里只按服务端返回的真实状态回写卡片。
  const cancelActiveTask = useCallback(async () => {
    if (pollTimerRef.current) {
      clearTimeout(pollTimerRef.current)
      pollTimerRef.current = null
    }
    setIsGenerating(false)
    pollErrorCountRef.current = 0
    const taskId = activeTaskIdRef.current
    activeTaskIdRef.current = null
    if (!taskId) {
      return
    }

    let status = ''
    let failure = ''
    let isNotFound = false
    try {
      status = (await cancelVideoTask(taskId)).status
    } catch (error) {
      failure = error instanceof Error ? error.message : String(error)
      // Detect "task not found" errors — the task belongs to another user or
      // has been purged. Do NOT restart polling for an unreachable task.
      isNotFound = isTaskUnreachableError(error)
    }

    if (status === 'CANCELLED') {
      updateTask(taskId, (task) => ({
        ...task,
        status: 'cancelled',
        progress: 100,
        completedAt: Date.now(),
      }))
      return
    }

    // Task is unreachable (belongs to another user or was deleted): mark it
    // failed locally and do NOT restart polling.
    if (isNotFound) {
      updateTask(taskId, (task) => ({
        ...task,
        status: 'failed',
        progress: 100,
        error: failure || 'Task not found',
        completedAt: Date.now(),
      }))
      return
    }

    // 取消没生效（请求失败，或到达服务端前任务已进终态）：恢复轮询让卡片跟随服务端
    // 真实状态，SUCCESS 会带回视频地址，FAILURE 由轮询自己报错——界面不再谎报已取消。
    activeTaskIdRef.current = taskId
    setIsGenerating(true)
    pollTimerRef.current = setTimeout(() => {
      pollTask(taskId)
    }, VIDEO_POLL_INTERVAL_MS)
    if (failure) {
      toast.error(t('Cancel request failed, the task may still be billed'), {
        description: failure,
      })
    } else if (status === 'SUCCESS') {
      toast.info(
        t(
          'The task finished before the cancel reached the server, so it was billed.'
        )
      )
    }
  }, [pollTask, t, updateTask])

  const stopPolling = useCallback(() => {
    void cancelActiveTask()
  }, [cancelActiveTask])

  const clearTasks = useCallback(() => {
    stopPolling()
    setVideoTasks([])
    saveVideoTasks([])
  }, [stopPolling])

  // Cleanup on unmount
  useEffect(() => {
    return () => {
      if (pollTimerRef.current) {
        clearTimeout(pollTimerRef.current)
      }
    }
  }, [])

  /**
   * Upload a media file to the Volcengine Files API.
   * Returns a MediaItem with local preview URL, remote URL, and duration.
   * Throws if duration exceeds limits (video ≤30s total, audio ≤15s total).
   */
  const uploadMediaItem = useCallback(
    async (
      file: File,
      type: 'image' | 'video' | 'audio',
      existingItems: MediaItem[]
    ): Promise<MediaItem> => {
      const localUrl = URL.createObjectURL(file)

      let duration: number | undefined
      if (type === 'video' || type === 'audio') {
        duration = await getMediaDuration(localUrl, type)

        // Check total duration limit
        const maxDuration =
          type === 'video' ? VIDEO_MAX_DURATION : AUDIO_MAX_DURATION
        const existingDuration = existingItems
          .filter((item) => item.type === type)
          .reduce((sum, item) => sum + (item.duration || 0), 0)
        if (existingDuration + duration > maxDuration) {
          URL.revokeObjectURL(localUrl)
          throw new Error(
            t('Total duration exceeds {{max}}s limit', { max: maxDuration })
          )
        }
      }

      // Upload to backend proxy
      setUploadProgress((prev) => ({ ...prev, [localUrl]: 0 }))
      try {
        const { url: remoteUrl } = await uploadFile(
          file,
          config.model,
          config.group,
          batchIdRef.current,
          (progress) => {
            setUploadProgress((prev) => ({ ...prev, [localUrl]: progress }))
          }
        )

        return {
          url: localUrl,
          remoteUrl,
          duration,
          type,
          name: file.name,
        }
      } catch (error) {
        URL.revokeObjectURL(localUrl)
        throw error
      } finally {
        // 失败也要移除在途标记，否则下一次提交仍会被上传检查拦截。
        setUploadProgress((prev) => {
          const next = { ...prev }
          delete next[localUrl]
          return next
        })
      }
    },
    [config.model, config.group, t]
  )

  return {
    videoTasks,
    isGenerating,
    submitVideo,
    // Sand AI has no cancellation endpoint. Clearing also cancels the task.
    stopPolling: isGenerating && isMagiTask ? undefined : stopPolling,
    clearTasks: isGenerating && isMagiTask ? undefined : clearTasks,
    uploadMediaItem,
    uploadProgress,
  }
}
