import { useState, type ReactNode } from "react"
import { toast } from "sonner"
import { cn } from "cn"

import { Group, LargeTitle, Segmented } from "@/components/kit"
import { Meta } from "@/components/request-parts"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import type { Settings } from "@/gen/pair/v1/pair_pb"
import { useDaemon, useSettings, useUpdateSettings } from "@/lib/queries"
import { daemon, errorText } from "@/lib/rpc"
import { duration, useNow } from "@/lib/time"
import { copyLater } from "@/lib/ui"

type Scope = "local" | "all" | "custom"

const hosts: Record<Exclude<Scope, "custom">, string> = { local: "127.0.0.1", all: "0.0.0.0" }

const loopback = (host: string) => host === "localhost" || host === "::1" || /^127\./.test(host)

const scopeOf = (host: string): Scope => (host === hosts.local ? "local" : host === hosts.all ? "all" : "custom")

/** SettingsView 是常驻进程的设置: 工作台的监听地址与认证, 应用后立即生效; 开启认证时为其他浏览器生成登录链接; 底部是运行信息. */
export function SettingsView() {
  const q = useSettings()
  return (
    <div className="flex flex-col gap-8">
      <LargeTitle title="设置" />
      {q.data ? (
        // 设置变化后以新值重建表单.
        <AccessForm key={`${q.data.host}/${q.data.auth}`} settings={q.data} />
      ) : (
        <Skeleton className="h-32 rounded-2xl" />
      )}
      {q.data?.authenticated && <LoginLinks urls={q.data.urls.length > 0 ? q.data.urls : [location.origin]} />}
      <Daemon />
    </div>
  )
}

/** Daemon 是常驻进程的运行信息. */
function Daemon() {
  const { data } = useDaemon()
  const now = useNow()
  if (!data) return null
  return (
    <Group header="常驻进程">
      <Meta
        className="px-4 py-3"
        items={[
          ["版本", data.version],
          ["PID", String(data.pid)],
          ["端口", String(data.port)],
          ["已运行", duration(now - Number(data.startedAt))],
        ]}
      />
    </Group>
  )
}

function AccessForm({ settings }: { settings: Settings }) {
  const [scope, setScope] = useState(scopeOf(settings.host))
  const [custom, setCustom] = useState(scopeOf(settings.host) === "custom" ? settings.host : "")
  const [auth, setAuth] = useState(settings.auth)
  const update = useUpdateSettings()
  const host = scope === "custom" ? custom.trim() : hosts[scope]
  // 监听其他设备可达的地址时始终认证.
  const forced = !loopback(host)
  const dirty = host !== settings.host || auth !== settings.auth

  const apply = () =>
    update.mutate(
      { host, auth },
      {
        onSuccess: (res) => {
          // 当前地址不再可达: 带一次性令牌转到新地址.
          if (res.redirect) location.href = res.redirect
          else toast("设置已生效")
        },
      },
    )

  return (
    <Group header="工作台访问">
      <Row label="监听范围" first>
        <Segmented
          value={scope}
          onChange={(v) => {
            update.reset()
            setScope(v)
          }}
          items={[
            { value: "local", label: "仅本机" },
            { value: "all", label: "所有网络" },
            { value: "custom", label: "指定地址" },
          ]}
        />
      </Row>
      {scope === "custom" && (
        <Row label="地址">
          <input
            value={custom}
            onChange={(e) => {
              update.reset()
              setCustom(e.target.value)
            }}
            placeholder="192.168.1.10"
            spellCheck={false}
            autoCapitalize="off"
            autoCorrect="off"
            className="h-8 w-56 rounded-lg bg-fill px-3 text-right font-mono text-[13px] outline-none placeholder:text-tertiary focus-visible:ring-[3px] focus-visible:ring-ring/30"
          />
        </Row>
      )}
      <Row label="需要登录" detail={forced ? "其他设备可以访问时始终需要登录" : undefined}>
        <Switch checked={auth || forced} disabled={forced} onChange={setAuth} />
      </Row>
      {update.isError && (
        <p className="hairline-t px-4 py-2.5 text-[13px] whitespace-pre-line text-destructive">{errorText(update.error)}</p>
      )}
      <div className="hairline-t flex justify-end px-4 py-2.5">
        <Button size="sm" disabled={!dirty || !host || update.isPending} onClick={apply}>
          应用
        </Button>
      </div>
    </Group>
  )
}

/** LoginLinks 为其他浏览器生成登录链接: 链接附带一次性令牌, 打开后换取会话. */
function LoginLinks({ urls }: { urls: string[] }) {
  const copyLink = (url: string) =>
    void copyLater(
      daemon.issueLogin({}).then((r) => `${url}/?token=${r.token}`),
      "已复制登录链接，10 分钟内有效，只能使用一次",
    )
  return (
    <Group header="登录链接">
      {urls.map((url, i) => (
        <Row key={url} label={<span className="font-mono text-[13px]">{url}</span>} first={i === 0}>
          <Button size="sm" variant="tinted" onClick={() => copyLink(url)}>
            复制登录链接
          </Button>
        </Row>
      ))}
    </Group>
  )
}

function Row({ label, detail, first, children }: { label: ReactNode; detail?: string; first?: boolean; children: ReactNode }) {
  return (
    <div className={cn("flex min-h-12 items-center gap-4 px-4 py-2", !first && "hairline-t")}>
      <div className="flex min-w-0 flex-1 flex-col">
        <span className="truncate text-[14px]">{label}</span>
        {detail && <span className="text-[12px] text-muted-foreground">{detail}</span>}
      </div>
      {children}
    </div>
  )
}

/** Switch 是 macOS 风格的开关. */
function Switch({ checked, disabled, onChange }: { checked: boolean; disabled?: boolean; onChange: (v: boolean) => void }) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={cn(
        "relative h-[22px] w-[38px] shrink-0 rounded-full transition-colors duration-200 outline-none focus-visible:ring-[3px] focus-visible:ring-ring/30 disabled:opacity-50",
        checked ? "bg-primary" : "bg-muted",
      )}
    >
      <span
        className={cn(
          "absolute top-[2px] left-[2px] size-[18px] rounded-full bg-white shadow-sm transition-transform duration-200",
          checked && "translate-x-4",
        )}
      />
    </button>
  )
}
