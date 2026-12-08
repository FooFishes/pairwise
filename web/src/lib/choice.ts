import { createContext } from "react"

import type { BlockItem } from "@/gen/pair/v1/pair_pb"

/** Choice 让决策卡片中的方案对比可以直接点选. */
export type Choice = {
  options: BlockItem[]
  defaultOption: string
  picked: string
  // onPick 为空时只展示, 不可选择.
  onPick?: (id: string) => void
}

export const ChoiceContext = createContext<Choice | null>(null)

/** ValueEditContext 提供改写可改的值的操作 (序号、旧值、新值); 为空时值只读. */
export const ValueEditContext = createContext<((index: number, old: string, value: string) => Promise<unknown>) | null>(null)
