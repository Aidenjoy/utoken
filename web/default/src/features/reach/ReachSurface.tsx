import { useRouterState } from '@tanstack/react-router'
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'

import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { useAuthStore } from '@/stores/auth-store'

import { requestPopup, track, useReach } from './api'
import { Creative } from './Creative'
import { Exposure } from './Exposure'
import type { Entry, Placement } from './types'

function surfacePage(path: string, search: string) {
  if (path === '/director/drama') return 'home'
  if (path.startsWith('/director')) return 'director'
  if (path.startsWith('/try-on/')) return 'tryon'
  if (path.startsWith('/viral-hero/')) return 'hero'
  if (path.startsWith('/viral-design/')) return 'design'
  if (path === '/canvas') return 'canvas'
  if (path === '/rewards') {
    return new URLSearchParams(search).get('tab') === 'membership'
      ? 'member'
      : 'rewards'
  }
  return ''
}

// The server selects and reserves one matching popup at a time. A navigation
// can open each trigger only once, including in React strict mode.
function Popups(props: { placement: Placement; items: Entry[] }) {
  const { placement, items } = props
  const [popup, setPopup] = useState<Entry | null>(null)
  const done = useRef(new Set<string>())
  const pending = useRef(false)
  const enabled = items.map((item) => item.Spec.Trigger).join(',')
  const [exclusive, setExclusive] = useState(false)
  useEffect(() => {
    if (!enabled || exclusive || popup) return
    const triggers = new Set(enabled.split(','))
    async function show(trigger: string) {
      if (
        !triggers.has(trigger) ||
        done.current.has(trigger) ||
        pending.current ||
        document.hidden ||
        document.querySelector('[role="dialog"],[role="alertdialog"]')
      ) {
        return
      }
      done.current.add(trigger)
      pending.current = true
      const item = await requestPopup(placement, trigger)
      pending.current = false
      if (item) setPopup(item)
    }
    function enter() {
      void show('enter')
    }
    function scroll(event: Event) {
      const el =
        event.target === document ? document.scrollingElement : event.target
      if (
        el instanceof Element &&
        el.scrollHeight > el.clientHeight &&
        el.scrollTop >= (el.scrollHeight - el.clientHeight) / 2
      ) {
        void show('scroll')
      }
    }
    let timer: number
    function idle() {
      window.clearTimeout(timer)
      if (triggers.has('idle') && !done.current.has('idle')) {
        timer = window.setTimeout(() => void show('idle'), 5000)
      }
    }
    enter()
    idle()
    document.addEventListener('visibilitychange', enter)
    document.addEventListener('scroll', scroll, true)
    const signals = [
      'pointermove',
      'keydown',
      'pointerdown',
      'scroll',
      'visibilitychange',
    ]
    for (const signal of signals) document.addEventListener(signal, idle, true)
    return () => {
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', enter)
      document.removeEventListener('scroll', scroll, true)
      for (const signal of signals) {
        document.removeEventListener(signal, idle, true)
      }
    }
  }, [placement, enabled, popup, exclusive])

  if (
    !popup ||
    !items.some((x) => x.ID === popup.ID && x.Revision === popup.Revision)
  ) {
    return null
  }
  function close() {
    if (!popup) return
    setPopup(null)
    setExclusive(popup.Spec.Exclusive)
    void track('close', popup, placement)
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) close()
      }}
    >
      <DialogContent className='max-h-[85dvh] overflow-y-auto sm:max-w-md'>
        <DialogTitle className='sr-only'>{popup.Spec.Title}</DialogTitle>
        <Exposure item={popup} placement={placement}>
          <Creative item={popup} placement={placement} close={close} />
        </Exposure>
      </DialogContent>
    </Dialog>
  )
}

function Slot(props: {
  items: Entry[]
  placement: Placement
  bottom?: boolean
}) {
  const rows = props.items.filter(
    (row) =>
      row.Kind !== 'popup' &&
      (row.Spec.Position === 'bottom') === !!props.bottom
  )
  if (!rows.length) return null
  return (
    <aside className='max-h-[24dvh] shrink-0 space-y-2 overflow-y-auto px-3 py-2'>
      {rows.map((item) => (
        <Exposure
          key={`${props.placement.Visit}-${item.ID}-${item.Revision}`}
          item={item}
          placement={props.placement}
        >
          <Creative item={item} placement={props.placement} />
        </Exposure>
      ))}
    </aside>
  )
}

// Keep the outlet in its original position, without keying it by navigation.
export function ReachSurface({ children }: { children: ReactNode }) {
  const uid = useAuthStore((s) => s.auth.user?.id)
  const location = useRouterState({ select: (s) => s.location })
  const page = surfacePage(location.pathname, location.searchStr)
  const placement = useMemo<Placement>(
    () => ({
      Page: page,
      Visit:
        uid && location.href ? (globalThis.crypto?.randomUUID?.() ?? '') : '',
    }),
    [page, location.href, uid]
  )
  const { data } = useReach<{ Rows: Entry[] }>(
    `?page=${page}&visit=${placement.Visit}`,
    !!page && !!placement.Visit
  )
  const items = page ? (data?.Rows ?? []) : []
  return (
    <>
      <Slot items={items} placement={placement} />
      {children}
      <Slot items={items} placement={placement} bottom />
      <Popups
        key={placement.Visit}
        placement={placement}
        items={items.filter((x) => x.Kind === 'popup')}
      />
    </>
  )
}
