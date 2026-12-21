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
import type { SystemTask } from '@/features/system-settings/types'

export type ColdStorageConfigSource = 'config' | 'env' | 'none'

export type ColdStorageConfigData = {
  configured: boolean
  enabled: boolean
  host: string
  port: number
  username: string
  database_name: string
  password_set: boolean
  updated_at: number
  source: ColdStorageConfigSource
  external_ready: boolean
}

export type ColdStorageConfigResponse = {
  success: boolean
  message: string
  data?: ColdStorageConfigData
}

export type ColdStorageConfigInput = {
  enabled: boolean
  host: string
  port: number
  username: string
  password: string
  database_name: string
}

export type ColdStorageSaveResponse = {
  success: boolean
  message: string
  data?: { password_set: boolean }
}

export type ColdStorageTestResponse = {
  success: boolean
  message: string
  data?: { latency_ms: number }
}

export type ColdMigratePayload = {
  mode?: 'migrate' | 'purge'
  batch_size: number
  batch_interval_ms: number
  max_rows_per_second: number
  max_batch_bytes: number
  window_start_minute: number
  window_end_minute: number
  source_timeout_ms: number
  target_timeout_ms: number
  slow_batch_ms: number
  max_consecutive_failures: number
  max_source_threads_running: number
  purge_max_id?: number
  purge_confirmed?: boolean
  control?: 'run' | 'pause' | 'cancel'
}

export type ColdMigratePhase =
  | 'running'
  | 'waiting_window'
  | 'paused'
  | 'cancelled'
  | 'completed'

export type ColdMigrateState = {
  mode: 'migrate' | 'purge'
  cursor: number
  source_max_id: number
  migrated_rows: number
  purged_rows: number
  purge_kept_rows: number
  remaining_rows: number
  progress: number
  configured_rate: number
  effective_rate: number
  effective_interval_ms: number
  throttle_events: number
  consecutive_failures: number
  clean_batches: number
  phase: ColdMigratePhase
  last_error: string
  started_at: number
}

export type ColdMigrateResult = {
  phase: ColdMigratePhase
  reason: string
  cursor: number
  migrated_rows: number
  purged_rows: number
  purge_kept_rows: number
  last_error: string
}

export type ColdMigrateTask = SystemTask<
  ColdMigratePayload,
  ColdMigrateState,
  ColdMigrateResult
>

export type ColdMigrationStatusData = {
  active: ColdMigrateTask | null
  latest: ColdMigrateTask | null
  source_max_id: number
  archive_active: boolean
  config_source: ColdStorageConfigSource
  external_ready: boolean
}

export type ColdMigrationStatusResponse = {
  success: boolean
  message: string
  data?: ColdMigrationStatusData
}

export type ColdMigrateTaskResponse = {
  success: boolean
  message: string
  data?: ColdMigrateTask
}
