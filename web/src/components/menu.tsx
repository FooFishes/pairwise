import { useRef, useState, type ReactNode } from "react"
import { ContextMenu, DropdownMenu } from "radix-ui"
import { EllipsisIcon } from "lucide-react"
import { cn } from "cn"

/** Action 是菜单项: armed 非空时为破坏性操作, 先选一次变为确认态, 再选一次才执行. */
export type Action = { label: string; onSelect: () => void; armed?: string; destructive?: boolean; separated?: boolean }

const menuContent =
  "z-50 min-w-44 overflow-hidden rounded-lg bg-popover/90 p-1 text-[13px] text-popover-foreground shadow-raised backdrop-blur-xl backdrop-saturate-200 outline-none data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:animate-in data-[state=open]:fade-in-0"
const menuItem =
  "flex h-7 cursor-default items-center rounded-md px-2.5 outline-none select-none data-highlighted:bg-primary data-highlighted:text-primary-foreground"
const menuSeparator = "mx-2.5 my-1 h-px bg-border"

/** useArmed 记下处于确认态的菜单项, 菜单关闭时清除. */
function useArmed() {
  const [armed, setArmed] = useState("")
  return { armed, setArmed, onOpenChange: (o: boolean) => !o && setArmed("") }
}

/** MenuItems 把菜单项渲染进右键菜单或下拉菜单, 两者的条目组件同形. */
function MenuItems({
  actions,
  Item: MenuItem,
  Separator,
  armed,
  setArmed,
}: {
  actions: Action[]
  Item: typeof ContextMenu.Item | typeof DropdownMenu.Item
  Separator: typeof ContextMenu.Separator | typeof DropdownMenu.Separator
  armed: string
  setArmed: (label: string) => void
}) {
  return actions.map((a) => (
    <div key={a.label} className="contents">
      {a.separated && <Separator className={menuSeparator} />}
      <MenuItem
        className={cn(menuItem, a.destructive && "text-destructive", armed === a.label && "bg-destructive! text-white!")}
        onSelect={(e) => {
          if (a.armed && armed !== a.label) {
            e.preventDefault()
            setArmed(a.label)
            return
          }
          a.onSelect()
        }}
      >
        {armed === a.label ? a.armed : a.label}
      </MenuItem>
    </div>
  ))
}

/** RowMenu 是行的右键菜单, 触发元素是带 group/node 的行容器, 菜单打开期间行保持高亮. */
export function RowMenu({ actions, children }: { actions: Action[]; children: ReactNode }) {
  const m = useArmed()
  // 从键盘打开时记下获得焦点的行, 关闭后焦点回到该行; 指针打开时不移动焦点, 免得留下焦点环.
  const opener = useRef<HTMLElement | null>(null)
  return (
    <ContextMenu.Root
      onOpenChange={(o) => {
        if (o) {
          const el = document.activeElement as HTMLElement | null
          opener.current = el?.hasAttribute("data-sidebar-item") ? el : null
        }
        m.onOpenChange(o)
      }}
    >
      <ContextMenu.Trigger asChild>{children}</ContextMenu.Trigger>
      <ContextMenu.Portal>
        <ContextMenu.Content
          loop
          className={menuContent}
          onCloseAutoFocus={(e) => {
            e.preventDefault()
            opener.current?.focus()
          }}
        >
          <MenuItems actions={actions} Item={ContextMenu.Item} Separator={ContextMenu.Separator} {...m} />
        </ContextMenu.Content>
      </ContextMenu.Portal>
    </ContextMenu.Root>
  )
}

/** MoreButton 是悬停时出现的更多按钮, 菜单与右键菜单相同. */
export function MoreButton({ actions }: { actions: Action[] }) {
  const m = useArmed()
  return (
    <DropdownMenu.Root onOpenChange={m.onOpenChange}>
      <DropdownMenu.Trigger asChild>
        <button
          type="button"
          tabIndex={-1}
          aria-label="更多操作"
          className="inline-flex size-6 items-center justify-center rounded-md text-muted-foreground opacity-0 outline-none group-hover/node:opacity-100 hover:bg-fill hover:text-foreground data-[state=open]:opacity-100"
        >
          <EllipsisIcon className="size-4" />
        </button>
      </DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content loop align="start" sideOffset={4} className={menuContent} onCloseAutoFocus={(e) => e.preventDefault()}>
          <MenuItems actions={actions} Item={DropdownMenu.Item} Separator={DropdownMenu.Separator} {...m} />
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  )
}

/** MenuButton 是点击打开的下拉菜单, 触发元素由调用方给出. */
export function MenuButton({ actions, children, align = "end" }: { actions: Action[]; children: ReactNode; align?: "start" | "end" }) {
  const m = useArmed()
  return (
    <DropdownMenu.Root onOpenChange={m.onOpenChange}>
      <DropdownMenu.Trigger asChild>{children}</DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content loop align={align} sideOffset={4} className={menuContent}>
          <MenuItems actions={actions} Item={DropdownMenu.Item} Separator={DropdownMenu.Separator} {...m} />
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  )
}
