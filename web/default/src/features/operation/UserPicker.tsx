import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
} from '@/components/ui/combobox'
import { useDebounce } from '@/hooks/use-debounce'
import { cn } from '@/lib/utils'

import { useOperation } from './lib/api'

export type AccountOption = { id: number; username: string }

// 选择器只提交明确选中的账号。输入文字（含纯数字用户名）只用于筛选。
export function UserPicker(props: {
  id: string
  uid: number
  resource: 'users' | 'account'
  search: string
  selected?: AccountOption | null
  onSearch: (text: string) => void
  onSelect: (item: AccountOption) => void
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const keyword = useDebounce(props.search.trim(), 300)
  const waiting = keyword !== props.search.trim()
  const matches = useOperation<AccountOption[]>(
    `${props.resource}?username=${encodeURIComponent(keyword)}`,
    props.uid,
    open && !waiting
  )
  const options = waiting || matches.isError ? [] : (matches.data ?? [])
  let empty = t('No results found')
  if (waiting || matches.isLoading) empty = t('Loading...')
  if (matches.isError) empty = t('Records unavailable')
  return (
    <Combobox<AccountOption>
      items={options}
      filter={null}
      onOpenChange={setOpen}
      itemToStringLabel={(item) => item.username}
      isItemEqualToValue={(a, b) => a.id === b.id}
      inputValue={props.selected?.username ?? props.search}
      value={props.selected ?? null}
      onInputValueChange={(text, details) => {
        // 收起候选时组件也会发出 input-clear，只有主动编辑才重置选中的账号。
        if (details.reason === 'input-change') props.onSearch(text)
      }}
      onValueChange={(item) => {
        if (item) props.onSelect(item)
      }}
    >
      <ComboboxInput
        id={props.id}
        maxLength={64}
        placeholder={t('Search by username')}
        className={cn(
          'h-9 w-full min-w-0 max-sm:h-10',
          props.resource === 'account' && 'sm:max-w-64'
        )}
      />
      <ComboboxContent>
        <ComboboxEmpty>{empty}</ComboboxEmpty>
        <ComboboxList>
          {(item: AccountOption) => (
            <ComboboxItem
              key={item.id}
              value={item}
              className='max-sm:min-h-10'
            >
              <span className='wrap-anywhere'>{item.username}</span>
            </ComboboxItem>
          )}
        </ComboboxList>
      </ComboboxContent>
    </Combobox>
  )
}
