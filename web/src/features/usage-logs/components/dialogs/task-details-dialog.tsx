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
import { Shield01Icon, Wrench01Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { Check, Copy, Info } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { StatusBadge } from '@/components/status-badge'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { formatModelDiscount } from '@/lib/discount'
import {
  formatLogQuota,
  formatTimestampToDate,
  formatUseTime,
} from '@/lib/format'
import { translateServerText } from '@/lib/server-error-message'

import { TASK_ACTIONS, TASK_STATUS } from '../../constants'
import { getTaskUpstreamProfit } from '../../lib/format'
import { taskActionMapper, taskStatusMapper } from '../../lib/mappers'
import { resolveTaskDetailAccess } from '../../lib/task-details'
import type { TaskLog } from '../../types'
import { PluginAuthorLink } from '../plugin-author-link'
import {
  DetailRow,
  DetailSection,
  RelayDetailsDialog,
  prettyJson,
  type RelayDetailRow,
} from './relay-details-dialog'

// Video-generation actions can fall back to the authenticated
// /v1/videos/{id}/content proxy when no direct result URL is available.
const VIDEO_ACTIONS = new Set<string>([
  TASK_ACTIONS.GENERATE,
  TASK_ACTIONS.TEXT_GENERATE,
  TASK_ACTIONS.FIRST_TAIL_GENERATE,
  TASK_ACTIONS.REFERENCE_GENERATE,
  TASK_ACTIONS.REMIX_GENERATE,
])

function formatTime(timestamp?: number): string {
  if (!timestamp || timestamp <= 0) return '-'
  return formatTimestampToDate(timestamp, 'seconds')
}

/**
 * 权限区块：补回 main 的「Admin Only」与「Root Diagnostics」。
 * 用户 / 渠道 / 分组 / 费用等管理字段已由 basicRows 展示，这里只补 main 独有、
 * 本版式缺失的字段：请求 ID / 请求路径 / 任务插件信息，以及超管诊断信息。
 * 门控统一走 resolveTaskDetailAccess（非管理员拿到空对象），后端也已按角色
 * 剥离 admin_info / root_info，前端门控只是第二道闸。
 */
function TaskAccessSections(props: {
  task: TaskLog
  isAdmin: boolean
  isRoot: boolean
}) {
  const { t } = useTranslation()
  const access = resolveTaskDetailAccess(
    props.task,
    props.isAdmin,
    props.isRoot
  )
  const plugin = access.plugin
  const runtime = access.runtime
  const adminInfo = props.task.admin_info
  const showAdminSection =
    props.isAdmin &&
    Boolean(adminInfo?.request_id || adminInfo?.request_path || plugin)

  return (
    <>
      {showAdminSection ? (
        <DetailSection
          icon={
            <HugeiconsIcon
              icon={Shield01Icon}
              className='size-3.5 text-blue-500'
              strokeWidth={2}
            />
          }
          label={t('Admin Only')}
        >
          {adminInfo?.request_id ? (
            <DetailRow
              label={t('Request ID')}
              mono
              value={adminInfo.request_id}
            />
          ) : null}
          {adminInfo?.request_path ? (
            <DetailRow
              label={t('Request Path')}
              mono
              value={adminInfo.request_path}
            />
          ) : null}
          {plugin ? (
            <>
              <DetailRow
                label={t('Task Plugin')}
                value={plugin.name || plugin.key}
              />
              <DetailRow label={t('Plugin key')} mono value={plugin.key} />
              <DetailRow
                label={t('Version')}
                mono
                value={plugin.version || '-'}
              />
              {plugin.author ? (
                <DetailRow
                  label={t('Plugin author')}
                  value={<PluginAuthorLink author={plugin.author} showUrl />}
                />
              ) : null}
            </>
          ) : null}
        </DetailSection>
      ) : null}

      {props.isRoot && props.task.root_info ? (
        <DetailSection
          icon={
            <HugeiconsIcon
              icon={Wrench01Icon}
              className='size-3.5 text-amber-500'
              strokeWidth={2}
            />
          }
          label={t('Root Diagnostics')}
        >
          {runtime ? (
            <>
              <DetailRow
                label={t('API Version')}
                mono
                value={String(runtime.api_version)}
              />
              <DetailRow
                label={t('Plugin Generation')}
                mono
                value={String(runtime.generation)}
              />
            </>
          ) : null}
          {access.upstreamTaskId ? (
            <DetailRow
              label={t('Upstream Task ID')}
              mono
              value={access.upstreamTaskId}
            />
          ) : null}
          {access.nodeName ? (
            <DetailRow label={t('Node Name')} mono value={access.nodeName} />
          ) : null}
        </DetailSection>
      ) : null}
    </>
  )
}

/**
 * 任务详情弹窗：任务形态详情的唯一真源。任务日志表格与使用日志表格
 * （关联到任务的行）都渲染本组件，保证两处详情逐字段一致、共用一套代码。
 * task=null（使用日志行关联任务尚在加载）时渲染同一外壳的空态，
 * 避免打开过程中在两种版式之间跳变。
 */
export function TaskDetailsDialog({
  task,
  isAdmin,
  isRoot,
  open,
  onOpenChange,
}: {
  task: TaskLog | null
  isAdmin: boolean
  isRoot: boolean
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const { copiedText, copyToClipboard } = useCopyToClipboard({ notify: false })

  const title = (
    <>
      <Info className='h-5 w-5' />
      {t('Protocol Details')}
    </>
  )
  const description = t('View the full request and response data for this task')

  if (!task) {
    return (
      <RelayDetailsDialog
        open={open}
        onOpenChange={onOpenChange}
        title={title}
        description={description}
        requestJson=''
        responseJson=''
      />
    )
  }

  const properties = task.properties ?? {}
  const model =
    properties.origin_model_name || properties.upstream_model_name || '-'
  const durationSec =
    task.finish_time && task.submit_time && task.finish_time >= task.submit_time
      ? task.finish_time - task.submit_time
      : 0

  const isSuccess = task.status === TASK_STATUS.SUCCESS
  const isVideoAction = VIDEO_ACTIONS.has(task.action)
  // 直链过期/报错时的鉴权代理回退；仅成功的视频任务适用。
  const videoProxyUrl =
    isSuccess && isVideoAction && task.task_id
      ? `/v1/videos/${task.task_id}/content`
      : ''

  // 传入参数优先展示用户提交的完整请求体快照（base64 已截断）；
  // 旧任务无快照时回退到 properties（仅含 prompt 与模型名）。
  const requestJson =
    prettyJson(task.request_data) || prettyJson(task.properties)
  const responseJson = prettyJson(task.data)
  const taskProfit = getTaskUpstreamProfit(task)

  const basicRows: RelayDetailRow[] = [
    {
      className: 'sm:col-span-2',
      label: t('Task ID'),
      mono: true,
      value: (
        <span className='inline-flex items-center gap-1.5'>
          <span className='break-all'>{task.task_id || '-'}</span>
          {task.task_id && (
            <button
              type='button'
              onClick={() => copyToClipboard(task.task_id)}
              title={t('Copy to clipboard')}
              className='text-muted-foreground hover:text-foreground shrink-0'
            >
              {copiedText === task.task_id ? (
                <Check className='size-3 text-green-600' />
              ) : (
                <Copy className='size-3' />
              )}
            </button>
          )}
        </span>
      ),
    },
    { label: t('Platform'), value: task.platform ? t(task.platform) : '-' },
    {
      label: t('Action'),
      value: t(taskActionMapper.getLabel(task.action)) || task.action || '-',
    },
    {
      label: t('Status'),
      value: (
        <StatusBadge
          label={t(
            taskStatusMapper.getLabel(task.status, task.status || 'Submitting')
          )}
          variant={taskStatusMapper.getVariant(task.status)}
          size='sm'
          copyable={false}
          className='-ml-1.5'
        />
      ),
    },
    { label: t('Progress'), value: task.progress || '-' },
    { label: t('Channel ID'), mono: true, value: task.channel_id || '-' },
    { label: t('User'), value: task.username || String(task.user_id ?? '-') },
    { label: t('Group'), value: task.group || '-' },
    { label: t('Cost'), mono: true, value: formatLogQuota(task.quota ?? 0) },
    // 渠道成本快照仅管理端 TaskDto 携带；用户侧 PublicTaskDto 无这些字段，
    // 区块整体不渲染（后端剥离是权威闸门）。
    ...(task.upstream_paid_quota != null
      ? [
          {
            label: t('Channel Discount (%)'),
            mono: true,
            value: formatModelDiscount(task.upstream_discount),
          },
          {
            label: t('Channel Receivable'),
            mono: true,
            value: formatLogQuota(
              task.upstream_receivable_quota ?? task.upstream_paid_quota
            ),
          },
          ...(task.upstream_credit_deducted != null &&
          task.upstream_credit_deducted !== 0
            ? [
                {
                  label: t('Credit Deducted'),
                  mono: true,
                  value: formatLogQuota(task.upstream_credit_deducted),
                },
              ]
            : []),
          {
            label: t('Channel Received'),
            mono: true,
            value: formatLogQuota(task.upstream_paid_quota),
          },
          {
            label: t('Profit'),
            mono: true,
            value: taskProfit == null ? '—' : formatLogQuota(taskProfit),
          },
        ]
      : []),
    {
      label: t('Submit Time'),
      mono: true,
      value: formatTime(task.submit_time),
    },
    { label: t('Start Time'), mono: true, value: formatTime(task.start_time) },
    {
      label: t('Finish Time'),
      mono: true,
      value: formatTime(task.finish_time),
    },
    {
      label: t('Duration'),
      mono: true,
      value: durationSec > 0 ? formatUseTime(durationSec) : '-',
    },
  ]

  return (
    <RelayDetailsDialog
      open={open}
      onOpenChange={onOpenChange}
      title={title}
      description={description}
      basicRows={basicRows}
      extraSections={
        <TaskAccessSections task={task} isAdmin={isAdmin} isRoot={isRoot} />
      }
      requestModel={model}
      upstreamModel={properties.upstream_model_name}
      requestUrl={properties.request_url}
      requestJson={requestJson}
      responseJson={responseJson}
      resultUrl={task.result_url}
      videoProxyUrl={videoProxyUrl}
      failReason={
        task.fail_reason
          ? translateServerText(t, task.fail_reason)
          : task.fail_reason
      }
    />
  )
}
