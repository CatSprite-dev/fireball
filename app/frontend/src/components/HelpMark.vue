<script setup lang="ts">
// Значок подсказки у цифры. Свой блок вместо title: WebKit в окне Wails на macOS title не показывает.
// Размер — в em от шрифта подписи, не выше её букв. «?» рисует ::before: сгенерированный текст не выделяется
// и не копируется, поэтому при копировании «Бумажная ? −359,88» знака в тексте нет.
// Блок в <body> с position: fixed, чтобы его не обрезали контейнеры с overflow.
import {nextTick, onBeforeUnmount, ref} from 'vue'

const props = defineProps<{text?: string}>()

const id = `help-${Math.random().toString(36).slice(2)}`
const mark = ref<HTMLElement>()
const tip = ref<HTMLElement>()
const open = ref(false)
const style = ref<Record<string, string>>({})
let timer = 0

function show() {
  if (!props.text) return
  clearTimeout(timer)
  timer = window.setTimeout(async () => {
    style.value = {visibility: 'hidden', top: '0', left: '0'}
    open.value = true
    window.addEventListener('scroll', hide, true)
    window.addEventListener('resize', hide)
    await nextTick()
    place()
  }, 150)
}

function hide() {
  clearTimeout(timer)
  open.value = false
  window.removeEventListener('scroll', hide, true)
  window.removeEventListener('resize', hide)
}

// Над значком, если сверху хватает места, иначе под ним; по горизонтали в пределах окна.
function place() {
  const m = mark.value?.getBoundingClientRect()
  const t = tip.value?.getBoundingClientRect()
  if (!m || !t) return
  const gap = 6
  const top = m.top - t.height - gap >= 0 ? m.top - t.height - gap : m.bottom + gap
  const left = Math.min(Math.max(8, m.left + m.width / 2 - t.width / 2), window.innerWidth - t.width - 8)
  style.value = {top: `${top}px`, left: `${left}px`}
}

onBeforeUnmount(hide)
</script>

<template>
  <abbr
    ref="mark"
    class="help"
    tabindex="0"
    :aria-describedby="open ? id : undefined"
    @mouseenter="show"
    @mouseleave="hide"
    @focus="show"
    @blur="hide"
    @keydown.esc="hide"
    aria-label="Подсказка"
  ></abbr>
  <Teleport to="body">
    <div v-if="open" :id="id" ref="tip" role="tooltip" class="tip" :style="style">{{ text }}</div>
  </Teleport>
</template>

<style scoped>
.help {
  position: relative;
  display: inline-block;
  width: .75em;
  height: .75em;
  margin-left: .3em;
  vertical-align: baseline;
  border: 1px solid var(--line);
  text-decoration: none;
  cursor: help;
  -webkit-user-select: none;
  user-select: none;
}
/* Знак — поверх рамки, без строки внутри значка: низ значка стоит на базовой линии подписи. */
.help::before {
  content: '?';
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: .6em;
  font-weight: 600;
  line-height: 1;
  letter-spacing: 0;
}
.tip {
  position: fixed;
  z-index: 100;
  max-width: 320px;
  padding: 8px 10px;
  border: 1px solid var(--line);
  background: var(--panel);
  color: var(--fg);
  font-family: var(--sans);
  font-size: 13px;
  line-height: 1.4;
  letter-spacing: 0;
  text-transform: none;
  font-weight: 400;
  white-space: normal;
  pointer-events: none;
}
</style>