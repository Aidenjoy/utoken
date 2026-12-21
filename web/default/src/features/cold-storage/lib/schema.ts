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
import * as z from 'zod'

import type { ColdMigratePayload, ColdStorageConfigInput } from '../types'

export const coldStorageConfigSchema = z.object({
  enabled: z.boolean(),
  host: z.string().trim().min(1).max(255),
  port: z.number().int().min(1).max(65535),
  username: z.string().trim().min(1).max(128),
  password: z.string().max(256),
  database_name: z.string().trim().min(1).max(128),
})

export type ColdStorageConfigFormValues = z.output<
  typeof coldStorageConfigSchema
>

export const EMPTY_CONFIG_FORM: ColdStorageConfigInput = {
  enabled: false,
  host: '',
  port: 3306,
  username: '',
  password: '',
  database_name: '',
}

const TIME_PATTERN = /^([01]\d|2[0-3]):[0-5]\d$/

// Bounds mirror service.ValidateLogBodyColdMigrateParams so the form rejects
// out-of-range values before they reach the API.
export const coldMigrateParamsSchema = z.object({
  batch_size: z.number().int().min(1).max(1000),
  batch_interval_ms: z.number().int().min(0).max(60000),
  max_rows_per_second: z.number().int().min(1).max(5000),
  max_batch_mb: z.number().int().min(1).max(64),
  window_start: z.string().regex(TIME_PATTERN),
  window_end: z.string().regex(TIME_PATTERN),
  source_timeout_ms: z.number().int().min(100).max(120000),
  target_timeout_ms: z.number().int().min(100).max(120000),
  slow_batch_ms: z.number().int().min(100).max(120000),
  max_consecutive_failures: z.number().int().min(1).max(20),
  max_source_threads_running: z.number().int().min(0).max(100000),
})

export type ColdMigrateParamsValues = z.output<typeof coldMigrateParamsSchema>

// Defaults mirror the backend engine defaults; window 00:00–00:00 means
// all day (start == end), matching inColdMigrateWindow.
export const DEFAULT_MIGRATE_PARAMS: ColdMigrateParamsValues = {
  batch_size: 200,
  batch_interval_ms: 500,
  max_rows_per_second: 400,
  max_batch_mb: 8,
  window_start: '00:00',
  window_end: '00:00',
  source_timeout_ms: 3000,
  target_timeout_ms: 10000,
  slow_batch_ms: 2000,
  max_consecutive_failures: 5,
  max_source_threads_running: 50,
}

export function timeToMinutes(value: string): number {
  const [hours, minutes] = value.split(':').map(Number)
  return hours * 60 + minutes
}

export function minutesToTime(value: number): string {
  const clamped = Math.min(1439, Math.max(0, Math.trunc(value)))
  const hours = Math.floor(clamped / 60)
  const minutes = clamped % 60
  return `${String(hours).padStart(2, '0')}:${String(minutes).padStart(2, '0')}`
}

export function migrateParamsToPayload(
  values: ColdMigrateParamsValues
): ColdMigratePayload {
  return {
    batch_size: values.batch_size,
    batch_interval_ms: values.batch_interval_ms,
    max_rows_per_second: values.max_rows_per_second,
    max_batch_bytes: values.max_batch_mb * 1024 * 1024,
    window_start_minute: timeToMinutes(values.window_start),
    window_end_minute: timeToMinutes(values.window_end),
    source_timeout_ms: values.source_timeout_ms,
    target_timeout_ms: values.target_timeout_ms,
    slow_batch_ms: values.slow_batch_ms,
    max_consecutive_failures: values.max_consecutive_failures,
    max_source_threads_running: values.max_source_threads_running,
  }
}
