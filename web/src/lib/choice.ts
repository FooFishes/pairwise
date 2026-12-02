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
