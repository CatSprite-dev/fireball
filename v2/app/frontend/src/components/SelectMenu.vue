<script setup lang="ts" generic="T extends string">
import {computed, onBeforeUnmount, onMounted, ref} from 'vue'

// Выпадающий список с подписью: «График Призрак сделок ⌄». Выбранный пункт с галочкой;
// закрывается выбором, кликом мимо и Escape.
const props = defineProps<{label: string; options: {value: T; title: string}[]}>()
const selected = defineModel<T>({required: true})

const open = ref(false)
const root = ref<HTMLElement | null>(null)
const current = computed(() => props.options.find(o => o.value === selected.value)?.title ?? selected.value)

function closeOutside(e: MouseEvent) {
  if (open.value && root.value && !root.value.contains(e.target as Node)) open.value = false
}
onMounted(() => document.addEventListener('mousedown', closeOutside))
onBeforeUnmount(() => document.removeEventListener('mousedown', closeOutside))

function pick(value: T) {
  selected.value = value
  open.value = false
}
</script>

<template>
  <div ref="root" class="menu" @keydown.esc="open = false">
    <button type="button" class="toggle" aria-haspopup="menu" :aria-expanded="open" @click="open = !open">
      <span class="label">{{ label }}</span>
      <span class="current">{{ current }}</span>
      <svg width="10" height="10" viewBox="0 0 12 12" aria-hidden="true">
        <path d="M2.5 4.5l3.5 3.5 3.5-3.5" fill="none" stroke="var(--fg)" stroke-width="1.6" />
      </svg>
    </button>
    <div v-if="open" class="popup" role="menu" :aria-label="label">
      <button
        v-for="o in options"
        :key="o.value"
        type="button"
        role="menuitemradio"
        class="item"
        :aria-checked="o.value === selected"
        @click="pick(o.value)"
      >
        <span class="check" aria-hidden="true">{{ o.value === selected ? '✓' : '' }}</span>{{ o.title }}
      </button>
    </div>
  </div>
</template>

<style scoped>
.menu {
  position: relative;
}
.toggle {
  height: 36px;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 0 12px;
  border: 1px solid var(--line);
  background: transparent;
  cursor: pointer;
}
.current {
  font-weight: 600;
  white-space: nowrap;
}
.popup {
  position: absolute;
  top: 40px;
  left: 0;
  z-index: 40;
  min-width: 100%;
  display: flex;
  flex-direction: column;
  padding: 4px 0;
  background: var(--panel);
  border: 1px solid var(--fg);
  box-shadow: 0 16px 40px rgba(0, 0, 0, .35);
}
.item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 14px 8px 10px;
  border: 0;
  background: transparent;
  color: var(--fg);
  font-weight: 600;
  text-align: left;
  white-space: nowrap;
  cursor: pointer;
}
.item:hover, .item:focus-visible {
  background: var(--line);
}
.check {
  width: 14px;
  color: var(--muted);
}
</style>
