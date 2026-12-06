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
import { useQuery } from '@tanstack/react-query'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { MultiSelect } from '@/components/multi-select'
import { getUsers, searchUsers } from '@/features/users/api'
import { useDebounce } from '@/hooks'

type UserPickerProps = {
  enabled: boolean
  selected: string[]
  onChange: (values: string[]) => void
}

export function UserPicker(props: UserPickerProps) {
  const { t } = useTranslation()
  const [search, setSearch] = useState('')
  const debouncedSearch = useDebounce(search, 300).trim()
  const labelCache = useRef(new Map<string, string>())

  const { data: initialUsersData } = useQuery({
    queryKey: ['users', 'group-picker'],
    queryFn: () => getUsers({ p: 1, page_size: 100 }),
    enabled: props.enabled,
    staleTime: 30 * 1000,
  })

  const { data: searchedUsersData } = useQuery({
    queryKey: ['users', 'group-picker-search', debouncedSearch],
    queryFn: () =>
      searchUsers({ keyword: debouncedSearch, p: 1, page_size: 20 }),
    enabled: props.enabled && debouncedSearch !== '',
    staleTime: 30 * 1000,
  })

  const options = useMemo(() => {
    const source = debouncedSearch
      ? (searchedUsersData?.data?.items ?? [])
      : (initialUsersData?.data?.items ?? [])
    return source.map((user) => ({
      value: String(user.id),
      label: `${user.username} (#${user.id})`,
    }))
  }, [debouncedSearch, initialUsersData, searchedUsersData])

  useEffect(() => {
    for (const option of options) {
      labelCache.current.set(option.value, option.label)
    }
  }, [options])

  const mergedOptions = useMemo(() => {
    const merged = new Map(options.map((o) => [o.value, o.label]))
    for (const value of props.selected) {
      const cached = labelCache.current.get(value)
      if (cached && !merged.has(value)) merged.set(value, cached)
    }
    return Array.from(merged, ([value, label]) => ({ value, label }))
  }, [options, props.selected])

  return (
    <MultiSelect
      options={mergedOptions}
      selected={props.selected}
      onChange={props.onChange}
      placeholder={t('Select users')}
      maxVisibleChips={4}
      remoteSearch
      onSearchChange={setSearch}
    />
  )
}