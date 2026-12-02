import { useSyncExternalStore } from "react"

const darkQuery = window.matchMedia("(prefers-color-scheme: dark)")

/** useDark 跟随系统的深色模式. */
export function useDark() {
  return useSyncExternalStore(
    (cb) => {
      darkQuery.addEventListener("change", cb)
      return () => darkQuery.removeEventListener("change", cb)
    },
    () => darkQuery.matches,
  )
}
