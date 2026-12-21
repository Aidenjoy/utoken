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
import { api } from '@/lib/api'

import type {
  ColdMigratePayload,
  ColdMigrateTaskResponse,
  ColdMigrationStatusResponse,
  ColdStorageConfigInput,
  ColdStorageConfigResponse,
  ColdStorageSaveResponse,
  ColdStorageTestResponse,
} from './types'

export async function getColdStorageConfig() {
  const res = await api.get<ColdStorageConfigResponse>(
    '/api/cold-storage/config'
  )
  return res.data
}

export async function saveColdStorageConfig(input: ColdStorageConfigInput) {
  const res = await api.put<ColdStorageSaveResponse>(
    '/api/cold-storage/config',
    input
  )
  return res.data
}

export async function testColdStorageConnection(input: ColdStorageConfigInput) {
  const res = await api.post<ColdStorageTestResponse>(
    '/api/cold-storage/config/test',
    input
  )
  return res.data
}

export async function getColdMigrationStatus() {
  const res = await api.get<ColdMigrationStatusResponse>(
    '/api/cold-storage/migration/status'
  )
  return res.data
}

export async function startColdMigration(
  payload: ColdMigratePayload,
  restart: boolean
) {
  const res = await api.post<ColdMigrateTaskResponse>(
    '/api/cold-storage/migration/start',
    { ...payload, restart }
  )
  return res.data
}

export async function controlColdMigration(
  action: 'pause' | 'cancel' | 'resume',
  tune?: Partial<ColdMigratePayload>
) {
  const res = await api.post<ColdMigrateTaskResponse>(
    '/api/cold-storage/migration/control',
    { action, ...tune }
  )
  return res.data
}

export async function startColdMigrationPurge(
  payload: ColdMigratePayload,
  confirmText: string
) {
  const res = await api.post<ColdMigrateTaskResponse>(
    '/api/cold-storage/migration/purge',
    { ...payload, confirm: true, confirm_text: confirmText }
  )
  return res.data
}
