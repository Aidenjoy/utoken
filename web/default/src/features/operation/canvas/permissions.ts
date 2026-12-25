export type Role = {
  id: string
  name: string
  permissions: string[]
  created_at: number
}
export type Menu = {
  id: string
  name: string
  icon: string
  sort: number
  route: string
  type: 'menu' | 'button'
  enabled: boolean
  permission: string
  created_at: number
}
export type DictionaryItem = {
  id: string
  value: string
  sort: number
  remark: string
  created_at: number
}
export type Dictionary = {
  id: string
  name: string
  type: string
  remark: string
  sort: number
  created_at: number
  items: DictionaryItem[]
}
export type Access = {
  revision: number
  roles: Role[]
  menus: Menu[]
  dictionaries: Dictionary[]
}
export type Permissions = Pick<Access, 'menus' | 'dictionaries' | 'roles'> & {
  permissions: string[]
}

export const scopes = {
  benefits: 'benefits',
  packs: 'products',
  plans: 'products',
  pricing: 'pricing',
  usage: 'usage',
  accounts: 'accounts',
  members: 'members',
  customers: 'shop',
  directory: 'users',
  access: 'access',
}
export type Tab = keyof typeof scopes

export function canOpen(
  data: Permissions | undefined,
  tab: Tab,
  write = false
) {
  // 已过滤禁用项。超级管理员即便关闭权限配置菜单也能从该入口恢复权限。
  if (!data?.permissions?.includes(scopes[tab])) return false
  return !write || data.permissions.includes(`${scopes[tab]}.write`)
}

// 精确匹配菜单路由。商品权限覆盖会员、超市两个入口，未单独指定时保留各自标题。
export function menuForTab(data: Permissions | undefined, tab: Tab) {
  const menus =
    data?.menus?.filter(
      (m) => m.type === 'menu' && m.enabled && m.permission === scopes[tab]
    ) ?? []
  return (
    menus.find((m) => m.route === `/operation?tab=${tab}`) ??
    menus.find((m) => !m.route)
  )
}

export function dictionaryValues(data: Permissions, type: string) {
  const items = data.dictionaries?.find((d) => d.type === type)?.items ?? []
  return [...items].sort((a, b) => a.sort - b.sort).map((i) => i.value)
}
