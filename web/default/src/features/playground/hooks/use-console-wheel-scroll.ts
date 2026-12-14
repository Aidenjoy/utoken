import { useRef, type RefObject, type WheelEvent } from 'react'

/**
 * 任务列表滚动容器与底部输入控台是兄弟节点，鼠标悬停在控台上时
 * 原生滚轮不会滚动列表。这里把控制台的滚轮事件转发给列表滚动容器；
 * 输入框、弹层列表等自身可滚动的元素仍保持原生滚动。
 */
export function useConsoleWheelScroll(): {
  scrollRef: RefObject<HTMLDivElement | null>
  handleConsoleWheel: (event: WheelEvent<HTMLDivElement>) => void
} {
  const scrollRef = useRef<HTMLDivElement>(null)

  function handleConsoleWheel(event: WheelEvent<HTMLDivElement>): void {
    const scroller = scrollRef.current
    if (!scroller) return

    // 事件目标到控制台之间若存在可纵向滚动的元素（编辑器、弹层列表），
    // 交给原生滚动，避免抢占其内部滚动。
    let node = event.target as HTMLElement | null
    while (node && node !== event.currentTarget) {
      const { overflowY } = getComputedStyle(node)
      if (
        (overflowY === 'auto' || overflowY === 'scroll') &&
        node.scrollHeight > node.clientHeight
      ) {
        return
      }
      node = node.parentElement
    }

    // deltaMode 1 为行滚动（部分浏览器鼠标滚轮），换算成像素。
    scroller.scrollTop +=
      event.deltaMode === 1 ? event.deltaY * 16 : event.deltaY
  }

  return { scrollRef, handleConsoleWheel }
}
