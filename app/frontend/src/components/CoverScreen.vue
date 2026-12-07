<script setup lang="ts">
import {computed} from 'vue'
import {syncStatus} from '../data'
import {stepLabel} from '../sync'

// Заглушка на всё окно, пока идёт скачивание (первая загрузка, «Скачать всё заново»): title и шаг
// обновления. failure не пустой — вместо этого причина, подробности из слота details и кнопки
// из слота actions. wide — карточка шире, для списка в details.
defineProps<{title: string; failure: string; wide?: boolean}>()

const step = computed(() => (syncStatus.value?.running ? stepLabel(syncStatus.value.step) : ''))
</script>

<template>
  <div class="screen" role="alertdialog" aria-modal="true" aria-labelledby="cover-text">
    <div class="card" :class="{wide}">
      <template v-if="failure">
        <p id="cover-text" role="alert">{{ failure }}</p>
        <slot name="details" />
        <span class="actions"><slot name="actions" /></span>
      </template>
      <template v-else>
        <p id="cover-text" aria-live="polite">{{ title }}</p>
        <p v-if="step" class="step" aria-live="polite">{{ step }}</p>
        <p class="muted">Не закрывайте окно, пока идёт скачивание.</p>
      </template>
    </div>
  </div>
</template>

<style scoped>
/* Ниже полосы прогресса (z-index 100 в App): она видна поверх заглушки. */
.screen {
  position: fixed;
  inset: 0;
  z-index: 90;
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--bg);
  --wails-draggable: drag;
}
.card {
  --wails-draggable: no-drag;
  width: min(420px, calc(100% - 32px));
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 14px;
  padding: 24px;
  border: 1px solid var(--line);
  background: var(--panel);
}
.card.wide {
  width: min(560px, calc(100% - 32px));
  max-height: calc(100% - 32px);
  overflow-y: auto;
}
p {
  margin: 0;
  font-size: 15px;
  line-height: 1.5;
}
.step {
  margin-top: -8px;
  font-family: var(--cond);
  font-weight: 600;
}
.actions {
  display: flex;
  gap: 8px;
}
.actions :slotted(.action) {
  height: 32px;
  padding: 0 12px;
  border: 1px solid var(--line);
  background: transparent;
  cursor: pointer;
}
.actions :slotted(.action.strong) {
  border-color: var(--fg);
  background: var(--fg);
  color: var(--inv);
  font-weight: 600;
}
.actions :slotted(.action:disabled) {
  opacity: .5;
  cursor: default;
}
</style>
