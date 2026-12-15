import { useEffect, useRef, type ReactNode } from 'react'

import { track } from './api'
import type { Entry, Placement } from './types'

// One uninterrupted second with at least half the creative visible. A long
// campaign can instead cover half of the viewport. Never count a hidden tab.
export function Exposure(props: {
  item: Entry
  placement: Placement
  children: ReactNode
}) {
  const element = useRef<HTMLDivElement>(null)
  const view = useRef<Promise<boolean> | null>(null)
  const { item, placement } = props
  useEffect(() => {
    const el = element.current
    if (
      !el ||
      !item.Analytics ||
      view.current ||
      !window.IntersectionObserver
    ) {
      return
    }
    let timer: number | undefined
    let observer: IntersectionObserver
    let visible = false
    function measure() {
      const dialog = document.querySelector(
        '[role="dialog"],[role="alertdialog"]'
      )
      if (!visible || document.hidden || (dialog && !dialog.contains(el))) {
        window.clearTimeout(timer)
        timer = undefined
        return
      }
      if (timer !== undefined || view.current) return
      timer = window.setTimeout(() => {
        if (document.hidden || !visible || !el?.isConnected) return
        view.current = track('view', item, placement)
        observer.disconnect()
      }, 1000)
    }
    function observe() {
      if (!el || view.current) return
      observer?.disconnect()
      const threshold = Math.min(
        0.5,
        window.innerHeight / Math.max(1, el.getBoundingClientRect().height) / 2
      )
      observer = new IntersectionObserver(
        (entries) => {
          for (const entry of entries) {
            visible =
              entry.isIntersecting && entry.intersectionRatio >= threshold
            measure()
          }
        },
        { threshold }
      )
      observer.observe(el)
    }
    observe()
    const size = new ResizeObserver(observe)
    size.observe(el)
    const modals = new MutationObserver(measure)
    modals.observe(document.body, { childList: true })
    window.addEventListener('resize', observe)
    document.addEventListener('visibilitychange', measure)
    return () => {
      window.clearTimeout(timer)
      observer.disconnect()
      size.disconnect()
      modals.disconnect()
      window.removeEventListener('resize', observe)
      document.removeEventListener('visibilitychange', measure)
    }
  }, [item, placement])

  return (
    <div
      ref={element}
      onClickCapture={(event) => {
        // A read toggle or close button is not a campaign conversion click.
        if (
          !(event.target as Element).closest(
            'a[href], [data-reach-action] button:enabled'
          )
        ) {
          return
        }
        void view.current?.then((ok) => ok && track('click', item, placement))
      }}
    >
      {props.children}
    </div>
  )
}
