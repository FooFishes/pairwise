import { useEffect, useState } from "react"

/** useNow 每秒刷新一次当前时间, 用于实时显示已等待时长. */
export function useNow(): number {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(t)
  }, [])
  return now
}

/** duration 把毫秒数写成「12 秒」「3 分钟」「1 小时 5 分」. */
export function duration(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000))
  if (s < 60) return `${s} 秒`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m} 分钟`
  const h = Math.floor(m / 60)
  if (h < 24) return m % 60 ? `${h} 小时 ${m % 60} 分钟` : `${h} 小时`
  return `${Math.floor(h / 24)} 天`
}

/** timeOfDay 是「14:05」, 用于已经写明日期的位置. */
export const timeOfDay = (ms: number) => new Date(ms).toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit" })

/** clock 把时间戳写成当天的「14:05」或更早的「12月3日 14:05」. */
export function clock(ms: number): string {
  const d = new Date(ms)
  return d.toDateString() === new Date().toDateString() ? timeOfDay(ms) : `${d.getMonth() + 1}月${d.getDate()}日 ${timeOfDay(ms)}`
}
