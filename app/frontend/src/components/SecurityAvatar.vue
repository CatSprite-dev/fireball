<script setup lang="ts">
import {computed, ref, watch} from 'vue'

// Кружок бумаги, как в таблице бумаг «Обзора»: логотип брокера; нет его или он не загрузился —
// первая буква имени на фирменном цвете (нет цвета — на сером). text — свой знак вместо буквы
// (у денег — символ валюты).
const props = defineProps<{logo: string; name: string; ticker: string; color: string; text?: string}>()

const broken = ref(false)
watch(() => props.logo, () => (broken.value = false))

const showLogo = computed(() => props.logo !== '' && !broken.value)
const letter = computed(() => props.text || (props.name || props.ticker).slice(0, 1).toUpperCase())
const style = computed(() => {
  const style: Record<string, string> = {}
  if (!showLogo.value && /^#[0-9a-f]{6}$/i.test(props.color)) {
    style.background = props.color
    style.color = light(props.color) ? '#0d0e10' : '#ffffff'
  }
  return style
})

// Светлый ли цвет "#rrggbb": тогда буква на нём тёмная.
function light(hex: string): boolean {
  const [r, g, b] = [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16))
  return 0.299 * r + 0.587 * g + 0.114 * b > 160
}
</script>

<template>
  <span class="avatar" :style="style" aria-hidden="true">
    <img v-if="showLogo" :src="logo" alt="" @error="broken = true" />
    <template v-else>{{ letter }}</template>
  </span>
</template>

<style scoped>
.avatar {
  flex: none;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  border-radius: 50%;
  overflow: hidden;
  vertical-align: middle;
  background: #3a3f47;
  color: var(--fg);
  font-family: var(--sans);
  font-size: 12px;
  font-weight: 600;
}
.avatar img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
</style>
