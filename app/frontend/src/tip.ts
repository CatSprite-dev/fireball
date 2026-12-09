import type {Directive} from 'vue'

// Подсказка при наведении: одна на всё окно, свой блок вместо title. WebKit в окне Wails на macOS title
// не показывает, а на Windows WebView2 рисует его белым системным окном. Блок в <body> с position: fixed,
// чтобы его не обрезали контейнеры с overflow; вид — класс tip в public/style.css. Ей пользуются значок «?»
// (HelpMark.vue) и директива v-tip у кнопок, заголовков и полей.

const tipId = 'tip'
let box: HTMLDivElement | null = null
let anchor: Element | null = null
let timer = 0
// Когда последний раз убрали показанную подсказку: переход к соседнему элементу в пределах warmMs
// показывает следующую сразу, без задержки v-tip.
let hiddenAt = 0
const warmMs = 300
// Задержки: значок «?» — короткая (его наводят, чтобы прочитать), v-tip — длинная, чтобы подсказки не
// всплывали, пока курсор просто проходит по кнопкам и заголовкам.
const markDelay = 150
const tipDelay = 600

function tipBox(): HTMLDivElement {
  if (!box) {
    box = document.createElement('div')
    box.id = tipId
    box.className = 'tip'
    box.setAttribute('role', 'tooltip')
    box.hidden = true
    document.body.append(box)
  }
  return box
}

// showTip — показать text у target через delay мс (по умолчанию как у значка «?»); пустой текст — ничего.
// Курсор ушёл раньше — hideTip отменяет показ.
export function showTip(target: Element, text: string, delay = markDelay) {
  clearTimeout(timer)
  if (!text) return
  timer = window.setTimeout(() => {
    hideTip()
    const b = tipBox()
    b.textContent = text
    b.style.visibility = 'hidden'
    b.hidden = false
    anchor = target
    target.setAttribute('aria-describedby', tipId)
    window.addEventListener('scroll', hide, true)
    window.addEventListener('resize', hide)
    place()
  }, delay)
}

// tipDelayNow — задержка v-tip: сразу, если подсказка показана или только что убрана (переход к соседнему).
function tipDelayNow(): number {
  return (box && !box.hidden) || Date.now() - hiddenAt < warmMs ? 0 : tipDelay
}

// hideTip — убрать подсказку; с target — только если она у него.
export function hideTip(target?: Element) {
  if (target && anchor && anchor !== target) return
  clearTimeout(timer)
  anchor?.removeAttribute('aria-describedby')
  anchor = null
  if (box && !box.hidden) {
    box.hidden = true
    hiddenAt = Date.now()
  }
  window.removeEventListener('scroll', hide, true)
  window.removeEventListener('resize', hide)
}

function hide() {
  hideTip()
}

// Над элементом, если сверху хватает места, иначе под ним; по горизонтали в пределах окна.
function place() {
  if (!box || !anchor) return
  const a = anchor.getBoundingClientRect()
  const t = box.getBoundingClientRect()
  const gap = 6
  const top = a.top - t.height - gap >= 0 ? a.top - t.height - gap : a.bottom + gap
  const left = Math.min(Math.max(8, a.left + a.width / 2 - t.width / 2), window.innerWidth - t.width - 8)
  box.style.top = `${top}px`
  box.style.left = `${left}px`
  box.style.visibility = ''
}

// v-tip="текст": подсказка при наведении мышью и при фокусе с клавиатуры (не после клика).
// Показ через 0,6 с; курсор ушёл раньше — не показывается; пока подсказка показана или только что убрана,
// у соседнего элемента сразу. Пустое значение — подсказки нет. Нажатие и Esc её убирают. v-tip.overflow — только когда текст элемента
// обрезан (шире самого элемента): полное название у обрезанного многоточием.
type Handlers = {enter: () => void; leave: () => void; focus: () => void; key: (e: KeyboardEvent) => void}
const texts = new WeakMap<HTMLElement, string>()

function tipText(el: HTMLElement, overflow: boolean): string {
  if (overflow && el.scrollWidth <= el.clientWidth) return ''
  return texts.get(el) ?? ''
}
const handlers = new WeakMap<HTMLElement, Handlers>()

export const vTip: Directive<HTMLElement, string | null | undefined> = {
  mounted(el, binding) {
    texts.set(el, binding.value ?? '')
    const h: Handlers = {
      enter: () => showTip(el, tipText(el, !!binding.modifiers.overflow), tipDelayNow()),
      leave: () => hideTip(el),
      focus: () => {
        if (el.matches(':focus-visible')) showTip(el, tipText(el, !!binding.modifiers.overflow), tipDelayNow())
      },
      key: e => {
        if (e.key === 'Escape') hideTip(el)
      },
    }
    handlers.set(el, h)
    el.addEventListener('mouseenter', h.enter)
    el.addEventListener('mouseleave', h.leave)
    el.addEventListener('mousedown', h.leave)
    el.addEventListener('focus', h.focus)
    el.addEventListener('blur', h.leave)
    el.addEventListener('keydown', h.key)
  },
  updated(el, binding) {
    const text = binding.value ?? ''
    texts.set(el, text)
    if (anchor !== el) return
    if (!text) {
      hideTip(el)
    } else if (box && box.textContent !== text) {
      box.textContent = text
      place()
    }
  },
  beforeUnmount(el) {
    hideTip(el)
    const h = handlers.get(el)
    if (!h) return
    el.removeEventListener('mouseenter', h.enter)
    el.removeEventListener('mouseleave', h.leave)
    el.removeEventListener('mousedown', h.leave)
    el.removeEventListener('focus', h.focus)
    el.removeEventListener('blur', h.leave)
    el.removeEventListener('keydown', h.key)
  },
}
