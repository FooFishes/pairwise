import { createContext } from "react"

import type { BlockItem } from "@/gen/pair/v1/pair_pb"

/** Choice 让决策卡片中的方案对比可以直接点选. */
export type Choice = {
  options: BlockItem[]
  defaultOption: string
  multiple: boolean
  picked: string[]
  // onPick 选中一个方案, 多选时再次选择即取消; 为空时只展示, 不可选择.
  onPick?: (id: string) => void
}

export const ChoiceContext = createContext<Choice | null>(null)

/** ValueEditContext 提供改写可改的值的操作 (序号、旧值、新值); 为空时值只读. */
export const ValueEditContext = createContext<((index: number, old: string, value: string) => Promise<unknown>) | null>(null)
