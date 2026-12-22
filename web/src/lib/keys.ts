import { useEffect, useRef } from "react"

/** useKeydown 在整个页面上监听按键; 已被输入框等元素处理的按键不再触发. */
export function useKeydown(handler: (e: KeyboardEvent) => void) {
  const latest = useRef(handler)
  useEffect(() => {
    latest.current = handler
  })
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!e.defaultPrevented && !e.isComposing) latest.current(e)
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [])
}
