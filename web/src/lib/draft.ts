import { useCallback, useState } from "react"

import { useProject } from "@/lib/queries"

/**
 * useDraft 是还没有提交的输入, 按项目与 key 存在本标签页中: 离开页面、关闭浮层或刷新后仍在.
 * 提交后调用 clear 清除. key 变化时组件应当重新挂载.
 */
export function useDraft<T>(key: string, initial: T): [T, (v: T) => void, () => void] {
  const id = `draft/${useProject()}/${key}`
  const [value, setValue] = useState<T>(() => {
    const saved = sessionStorage.getItem(id)
    return saved === null ? initial : (JSON.parse(saved) as T)
  })
  const set = useCallback(
    (v: T) => {
      setValue(v)
      sessionStorage.setItem(id, JSON.stringify(v))
    },
    [id],
  )
  const clear = useCallback(() => sessionStorage.removeItem(id), [id])
  return [value, set, clear]
}
