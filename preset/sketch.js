// Pairwise 草图预设: 行为层与运行时.
// 显示端把草图文件的原文以 JSON 字符串放进 <script type="application/json" id="sk-source">, 再加载本文件.
// 根元素 <html> 的属性: mode="try" (动手试) 或 "side" (并排看); theme="light" 或 "dark", 省略时跟随系统. 两者变化时显示端重新加载文档.
// 根元素的 token 属性由显示端为每份文档生成, 草图发出的消息都带上它, 显示端据此丢弃已被替换的文档发来的消息.
// 本文件与外框只通过 postMessage 通信, 消息都带 pair: "sketch":
//   草图 → 外框: ready {states}、state {state}、size {height}、hover {n}、error {message}、
//               places {places} (当前显示的编号元素的位置 {n, x, y, w, h}, 外框据此把规则排在元素旁边; 并排看时为空)、
//               leave (文档被卸载; 外框没有替换文档时, 说明草图离开了自己的页面)、
//               pick {n} (点选模式下开发者点选的编号, 点在没有编号的地方时为空)、
//               edit {index, old, text} (编辑模式下开发者改写的文字)
//   外框 → 草图: set {state} (切换到这个状态)、
//               hl {n} (n 为空时取消高亮; 元素不在当前状态时, 草图临时切换到第一个有它的状态, 取消高亮后切换回来)、tool {tool} (tool 为 "note" 时进入点选模式, "edit" 时进入编辑模式, 为空时退出)
// 根元素的 start 属性是初始状态, 显示端在草图改写后重新加载时用它保留开发者所在的状态.
// 编辑模式: 草图原文 <sketch> 根元素内的非空白文字按出现顺序编号, 只含一段文字、没有子元素的元素带 sk-text 属性 (值为文字的序号),
// 编辑模式下这些元素可以直接改写; 序号与 internal/doc 中 SketchText 的编号一致, 显示端据此改写草图文件.
// 行为层: show-when="状态 状态" 只在这些状态下显示; goto="状态" 点击后切换; after="3s:状态" 元素显示若干秒后切换.
// 草图的 <script> 以 sketch 与 root 两个参数运行, 每个实例各运行一次:
//   sketch.state、sketch.states、sketch.frozen (并排看时为真)、sketch.set(状态)、sketch.on(回调)、
//   sketch.after(毫秒, 回调)、sketch.every(毫秒, 回调)、sketch.cancel(id). 计时器在重置时清除, 并排看时不运行.
;(() => {
  const html = document.documentElement
  const mode = html.getAttribute("mode") === "side" ? "side" : "try"
  const token = html.getAttribute("token") || ""
  const post = (msg) => parent.postMessage({ pair: "sketch", token, ...msg }, "*")
  let failed = false

  function fail(err) {
    if (failed) return
    failed = true
    const message = err instanceof Error ? err.message : String(err)
    document.body.replaceChildren()
    post({ type: "error", message })
  }
  // ResizeObserver 回调里改动布局时浏览器会报告「ResizeObserver loop」, 这不是草图的错误.
  window.addEventListener("error", (e) => {
    if (!e.error && /^ResizeObserver loop/.test(e.message)) return
    fail(e.error || e.message)
  })
  window.addEventListener("unhandledrejection", (e) => fail(e.reason))

  // guard 包装草图脚本的回调: 回调抛出的错误同样显示为「草图出错」.
  const guard = (fn) => (...args) => {
    try {
      return fn(...args)
    } catch (e) {
      fail(e)
    }
  }

  function parse() {
    const tpl = document.createElement("template")
    tpl.innerHTML = JSON.parse(document.getElementById("sk-source").textContent)
    const root = tpl.content.querySelector("sketch")
    if (!root) throw new Error("草图的根元素不是 <sketch>")
    for (const s of tpl.content.querySelectorAll("style")) document.head.append(s)
    const scripts = [...root.querySelectorAll("script")].map((s) => {
      s.remove()
      return s.textContent
    })
    // 按出现顺序给非空白文字编号; 只含这一段文字的元素记下序号, 编辑模式下可以改写.
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
    let index = 0
    for (let t = walker.nextNode(); t; t = walker.nextNode()) {
      if (!t.data.trim()) continue
      const el = t.parentElement
      const only = [...el.childNodes].every((c) => c === t || (c.nodeType === Node.TEXT_NODE && !c.data.trim()))
      if (el !== root && only) el.setAttribute("sk-text", String(index))
      index++
    }
    const body = document.createDocumentFragment()
    body.append(...root.childNodes)
    const states = (root.getAttribute("states") || "").split(/\s+/).filter(Boolean)
    return { states, scripts, body }
  }

  function instance(src, state, frozen) {
    const el = document.createElement("div")
    el.className = "sk-instance"
    el.append(src.body.cloneNode(true))
    const timers = new Set()
    const behaviour = new Set()
    const listeners = []
    let cur = state
    // 临时切换之前所在的状态, 没有临时切换时为 null.
    let peeked = null
    let shown = false
    const clear = (set) => {
      for (const id of set) {
        clearTimeout(id)
        clearInterval(id)
      }
      set.clear()
    }
    const api = {
      states: src.states,
      frozen,
      get state() {
        return cur
      },
      set(s) {
        cur = s
        peeked = null
        apply()
        hover()
        for (const fn of listeners) guard(fn)(s)
        if (!frozen) post({ type: "state", state: s })
      },
      on(fn) {
        listeners.push(fn)
      },
      after(ms, fn) {
        if (frozen) return 0
        const id = setTimeout(() => {
          timers.delete(id)
          guard(fn)()
        }, ms)
        timers.add(id)
        return id
      },
      every(ms, fn) {
        if (frozen) return 0
        const id = setInterval(guard(fn), ms)
        timers.add(id)
        return id
      },
      cancel(id) {
        clearTimeout(id)
        clearInterval(id)
        timers.delete(id)
      },
    }

    // apply 按当前状态显示元素, 并为显示中的 after 元素重新计时.
    function apply() {
      el.setAttribute("state", cur)
      for (const e of el.querySelectorAll("[show-when]")) {
        const off = !e.getAttribute("show-when").split(/\s+/).includes(cur)
        // 切换状态时新出现的元素淡入; 首次显示与并排看时没有动画.
        if (shown && !off && e.classList.contains("sk-off")) e.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 180, easing: "ease-out" })
        e.classList.toggle("sk-off", off)
      }
      shown = !frozen
      clear(behaviour)
      if (frozen || peeked !== null) return
      for (const e of el.querySelectorAll("[after]")) {
        if (e.closest(".sk-off")) continue
        const m = /^\s*(\d+(?:\.\d+)?)(ms|s)\s*:\s*(\S+)\s*$/.exec(e.getAttribute("after"))
        if (!m) throw new Error(`after 属性「${e.getAttribute("after")}」应写成「3s:状态」`)
        const ms = Number(m[1]) * (m[2] === "s" ? 1000 : 1)
        const id = setTimeout(guard(() => api.set(m[3])), ms)
        behaviour.add(id)
      }
    }

    el.addEventListener("click", (e) => {
      const t = e.target.closest("[goto]")
      if (t && el.contains(t) && !frozen && !tool) guard(() => api.set(t.getAttribute("goto")))()
    })
    return {
      el,
      start() {
        for (const code of src.scripts) new Function("sketch", "root", code)(api, el)
        api.set(cur)
      },
      // 编辑模式下暂停 after 计时, 不让状态在改写文字时切换; 退出时按当前状态重新计时.
      pause() {
        clear(behaviour)
      },
      resume() {
        apply()
      },
      set: api.set,
      // peek 临时切换到第一个显示 [n] 元素的状态, n 为空时切换回来; 不通知草图的脚本, 不启动计时.
      peek(n) {
        const back = peeked ?? cur
        const has = (e, s) => {
          for (let w = e.closest("[show-when]"); w; w = w.parentElement?.closest("[show-when]")) {
            if (!w.getAttribute("show-when").split(/\s+/).includes(s)) return false
          }
          return true
        }
        const els = n == null ? [] : [...el.querySelectorAll(`[n="${CSS.escape(String(n))}"]`)]
        const to = els.some((e) => has(e, back)) ? back : (src.states.find((s) => els.some((e) => has(e, s))) ?? back)
        if (to === cur) return
        cur = to
        peeked = to === back ? null : back
        apply()
        post({ type: "state", state: to })
      },
    }
  }

  // layout 决定并排看的排列: 先上下排列量出各状态的高度, 再试着并排; 并排后内容溢出或明显变高时改回上下排列.
  function layout(grid) {
    grid.classList.add("stack")
    const tall = [...grid.children].map((c) => c.offsetHeight)
    grid.classList.remove("stack")
    const cramped = [...grid.children].some((c, i) => c.scrollWidth > c.clientWidth + 1 || c.offsetHeight > tall[i] * 1.35)
    grid.classList.toggle("stack", cramped)
  }

  const instances = []

  function render() {
    const src = parse()
    post({ type: "ready", states: src.states })
    if (mode === "side" && src.states.length > 0) {
      const grid = document.createElement("div")
      grid.className = "sk-side"
      document.body.append(grid)
      const all = src.states.map((s) => {
        const cell = document.createElement("div")
        cell.className = "sk-cell"
        const label = document.createElement("div")
        label.className = "sk-label"
        label.append("状态 ", Object.assign(document.createElement("b"), { textContent: s }))
        const i = instance(src, s, true)
        instances.push(i)
        cell.append(label, i.el)
        grid.append(cell)
        return i
      })
      for (const i of all) i.start()
      // 只在宽度变化时重新决定排列; 排列本身改变的是高度, 不会引起再次排列.
      let width = 0
      new ResizeObserver(() => {
        if (document.body.clientWidth === width) return
        width = document.body.clientWidth
        layout(grid)
      }).observe(document.body)
    } else {
      const start = html.getAttribute("start")
      const i = instance(src, src.states.includes(start) ? start : src.states[0] || "", false)
      instances.push(i)
      document.body.append(i.el)
      i.start()
    }
  }

  let height = -1
  let placed = ""
  function size() {
    const h = failed ? 0 : Math.ceil(html.getBoundingClientRect().height)
    if (h !== height) post({ type: "size", height: (height = h) })
    const places = []
    for (const el of mode === "side" ? [] : document.querySelectorAll(".sk-instance [n]")) {
      const b = el.getBoundingClientRect()
      const n = el.getAttribute("n")
      if (b.width > 0 && !places.some((p) => p.n === n)) places.push({ n, x: b.x, y: b.y, w: b.width, h: b.height })
    }
    const key = JSON.stringify(places)
    if (key !== placed) post({ type: "places", places })
    placed = key
  }

  // hover 上报鼠标下的编号. 状态切换后鼠标下的元素可能已经换了, 而鼠标不动时浏览器不更新 :hover,
  // 所以记下鼠标的位置, 状态切换后按位置重新取鼠标下的元素.
  let hovered = null
  let pointer = null
  function hover(target = pointer && document.elementFromPoint(pointer.x, pointer.y)) {
    const n = target?.closest?.("[n]")?.getAttribute("n") ?? null
    if (n !== hovered) post({ type: "hover", n: (hovered = n) })
  }
  document.addEventListener("mousemove", (e) => {
    pointer = { x: e.clientX, y: e.clientY }
  })
  document.addEventListener("mouseover", (e) => hover(e.target))
  document.addEventListener("mouseleave", () => {
    pointer = null
    if (hovered !== null) post({ type: "hover", n: (hovered = null) })
  })

  // 点选与编辑模式. 捕获阶段拦下点击: 点选模式下点击只用来选元素, 编辑模式下点击不触发 goto.
  let tool = ""
  function setTool(next) {
    if (next === tool) return
    tool = next
    if (tool) html.setAttribute("tool", tool)
    else html.removeAttribute("tool")
    for (const el of document.querySelectorAll(".sk-instance [sk-text]")) {
      if (tool === "edit") {
        el.setAttribute("contenteditable", "plaintext-only")
        el.setAttribute("spellcheck", "false")
        el.dataset.skOld = el.textContent
      } else {
        el.removeAttribute("contenteditable")
      }
    }
    for (const i of instances) {
      if (tool === "edit") i.pause()
      else i.resume()
    }
  }
  document.addEventListener(
    "click",
    (e) => {
      if (tool === "note") {
        e.preventDefault()
        e.stopPropagation()
        post({ type: "pick", n: e.target.closest?.("[n]")?.getAttribute("n") ?? null })
      } else if (tool === "edit") {
        e.stopPropagation()
        if (!e.target.closest?.("[sk-text]")) e.preventDefault()
      }
    },
    true,
  )
  document.addEventListener("keydown", (e) => {
    const el = e.target.closest?.("[sk-text]")
    if (tool !== "edit" || !el) return
    if (e.key === "Escape") el.textContent = el.dataset.skOld
    if (e.key === "Escape" || e.key === "Enter") {
      e.preventDefault()
      el.blur()
    }
  })
  // 改写的文字在失焦时交给外框; 原文首尾的空白保留, 改成空白时还原.
  document.addEventListener("focusout", (e) => {
    const el = e.target.closest?.("[sk-text]")
    if (tool !== "edit" || !el) return
    const old = el.dataset.skOld
    const next = el.textContent.trim()
    if (!next || next === old.trim()) {
      el.textContent = old
      return
    }
    const text = old.match(/^\s*/)[0] + next + old.match(/\s*$/)[0]
    post({ type: "edit", index: Number(el.getAttribute("sk-text")), old, text })
  })

  window.addEventListener("message", (e) => {
    const m = e.data
    if (e.source !== parent || !m || m.pair !== "sketch") return
    if (m.type === "tool") setTool(m.tool || "")
    if (m.type === "set") for (const i of instances) guard(i.set)(m.state)
    if (m.type === "hl") {
      if (mode !== "side" && !tool) for (const i of instances) i.peek(m.n)
      for (const el of document.querySelectorAll(".sk-hl")) el.classList.remove("sk-hl")
      if (m.n == null) return
      for (const el of document.querySelectorAll(`.sk-instance [n="${CSS.escape(String(m.n))}"]`)) el.classList.add("sk-hl")
    }
    size()
  })

  try {
    render()
  } catch (e) {
    fail(e)
  }
  // 解析期间还没有布局, 高度在 load 之后与每次尺寸变化时上报.
  // 不在视口内的跨源 iframe 会被浏览器暂停渲染, ResizeObserver 不触发, 所以另外定时检查, 高度变化时才上报.
  new ResizeObserver(size).observe(html)
  window.addEventListener("load", size)
  setInterval(size, 500)
  // 内容安全策略管不到草图自身的跳转, 文档卸载时告诉外框.
  window.addEventListener("pagehide", () => post({ type: "leave" }))
})()
