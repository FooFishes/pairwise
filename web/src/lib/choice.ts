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

/** CodeEditContext 提供改写行内代码的操作 (序号、旧值、新值); 为空时行内代码只读. */
export const CodeEditContext = createContext<((index: number, old: string, value: string) => Promise<unknown>) | null>(null)
