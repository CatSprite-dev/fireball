<script setup lang="ts">
// Значок подсказки у цифры; подсказка — общая для окна (src/tip.ts), вместо title.
// Размер — в em от шрифта подписи, не выше её букв. «?» рисует ::before: сгенерированный текст не выделяется
// и не копируется, поэтому при копировании «Бумажная ? −359,88» знака в тексте нет.
import {onBeforeUnmount, ref} from 'vue'
import {hideTip, showTip} from '../tip'

const props = defineProps<{text?: string}>()
const mark = ref<HTMLElement>()

function show() {
  if (mark.value) showTip(mark.value, props.text ?? '')
}
function hide() {
  if (mark.value) hideTip(mark.value)
}
onBeforeUnmount(hide)
</script>

<template>
  <abbr
    ref="mark"
    class="help"
    tabindex="0"
    @mouseenter="show"
    @mouseleave="hide"
    @focus="show"
    @blur="hide"
    @keydown.esc="hide"
    aria-label="Подсказка"
  ></abbr>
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
</style>