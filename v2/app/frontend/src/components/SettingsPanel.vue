<script setup lang="ts">
import {onBeforeUnmount, onMounted, ref} from 'vue'
import {PortfolioService} from '../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import {dateTime} from '../format'
import {errorText, syncStatus} from '../data'

// Панель «Настройки» справа поверх окна, как «Другие показатели»: токен и данные.
const emit = defineEmits<{close: []; changeToken: []}>()

const closeButton = ref<HTMLButtonElement | null>(null)
function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') emit('close')
}
onMounted(() => {
  document.addEventListener('keydown', onKey)
  closeButton.value?.focus()
})
onBeforeUnmount(() => document.removeEventListener('keydown', onKey))

// «Пересинхронизировать всё» — после подтверждения прямо в панели.
const confirming = ref(false)
const message = ref('')
async function resync() {
  confirming.value = false
  try {
    message.value = (await PortfolioService.ResyncAll()) ? '' : 'Обновление уже идёт, попробуйте после него'
  } catch (e) {
    message.value = errorText(e)
  }
}
</script>

<template>
  <div class="backdrop" @click="emit('close')"></div>
  <aside class="panel" role="dialog" aria-modal="true" aria-labelledby="settings-title">
    <div class="head">
      <h2 id="settings-title" class="label">Настройки</h2>
      <button ref="closeButton" type="button" class="close" aria-label="Закрыть" @click="emit('close')">
        <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
          <path d="M2 2l8 8M10 2l-8 8" stroke="var(--fg)" stroke-width="1.6" />
        </svg>
      </button>
    </div>

    <section class="block">
      <span class="label">Токен</span>
      <span v-if="syncStatus?.result === 'unauthorized'" class="value neg">Не принят</span>
      <span v-else class="value">Подключён</span>
      <button type="button" class="action" @click="emit('changeToken')">Сменить токен</button>
    </section>

    <section class="block">
      <span class="label">Данные</span>
      <span class="value">
        <template v-if="syncStatus?.running">Обновляю…</template>
        <template v-else-if="syncStatus?.syncedAt">Обновлено {{ dateTime(syncStatus.syncedAt) }}</template>
        <template v-else>Ещё не обновлялись</template>
      </span>
      <template v-if="confirming">
        <p class="note">Скачать все операции заново? Это займёт около минуты.</p>
        <span class="actions">
          <button type="button" class="action strong" @click="resync">Скачать</button>
          <button type="button" class="action" @click="confirming = false">Отмена</button>
        </span>
      </template>
      <button v-else type="button" class="action" :disabled="syncStatus?.running" @click="confirming = true; message = ''">
        Пересинхронизировать всё
      </button>
      <p v-if="message" class="note muted">{{ message }}</p>
      <p v-if="syncStatus?.result === 'error'" class="note muted">Последнее обновление не удалось: {{ syncStatus.error }}</p>
    </section>
    <div class="rest"></div>
  </aside>
</template>

<style scoped>
.backdrop {
  position: fixed;
  inset: 0;
  z-index: 50;
  background: rgba(0, 0, 0, .45);
}
.panel {
  position: fixed;
  top: 0;
  right: 0;
  bottom: 0;
  z-index: 51;
  width: min(360px, 100%);
  display: flex;
  flex-direction: column;
  gap: 1px;
  background: var(--line);
  border-left: 1px solid var(--line);
  box-shadow: -16px 0 40px rgba(0, 0, 0, .35);
  --wails-draggable: no-drag;
}
.head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-height: 50px;
  padding: 0 12px 0 16px;
  background: var(--panel);
}
h2 {
  margin: 0;
}
.close {
  width: 34px;
  height: 34px;
  display: flex;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--line);
  background: transparent;
  cursor: pointer;
}
.block {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
  padding: 14px 16px;
  background: var(--panel);
}
.value {
  font-size: 15px;
  font-weight: 600;
}
.actions {
  display: flex;
  gap: 8px;
}
.action {
  height: 32px;
  padding: 0 12px;
  border: 1px solid var(--line);
  background: transparent;
  cursor: pointer;
}
.action.strong {
  border-color: var(--fg);
  background: var(--fg);
  color: var(--inv);
  font-weight: 600;
}
.action:disabled {
  opacity: .5;
  cursor: default;
}
.note {
  margin: 0;
  font-size: 12px;
}
.rest {
  flex: 1;
  background: var(--panel);
}
</style>
