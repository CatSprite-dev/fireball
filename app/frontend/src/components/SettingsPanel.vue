<script setup lang="ts">
import {onBeforeUnmount, onMounted, ref} from 'vue'
import {dateTime} from '../format'
import {Application} from '@wailsio/runtime'
import {columnsStorage, errorText, syncStatus} from '../data'
import {LogService} from '../../bindings/github.com/CatSprite-dev/fireball/v2/app'
import {DataService} from '../../bindings/github.com/CatSprite-dev/fireball/v2/internal/userdata'

// Панель «Настройки» справа поверх окна, как «Другие показатели»: токен и данные. Открывается и поверх
// заглушки на всё окно (CoverScreen), поэтому выше её, но ниже полосы прогресса.
// resync — человек подтвердил «Скачать всё заново»: дальше заглушка на всё окно (ResyncScreen).
const emit = defineEmits<{close: []; changeToken: []; resync: []; checkUpdates: []}>()
defineProps<{removalOnly: boolean}>()
const removing = ref(false)
const confirmRemoval = ref(false)
const removalError = ref('')
const stopped = ref(false)

async function removeData() {
  if (removing.value || stopped.value) return
  removing.value = true
  removalError.value = ''
  try {
    removalError.value = await DataService.RemoveData()
    stopped.value = true
  } catch (e) {
    removalError.value = errorText(e)
    removing.value = false
    return
  }
  try {
    localStorage.removeItem(columnsStorage)
    localStorage.removeItem('positions.columns.v2')
    localStorage.removeItem('positions.columns.v1')
  } catch {
    removalError.value += ' Не удалось удалить настройки колонок.'
  }
  removing.value = false
  if (!removalError.value) await quit()
}

async function quit() {
  try {
    await Application.Quit()
  } catch {
    removalError.value = 'Закройте приложение вручную.'
  }
}

function close() {
  if (!removing.value && !stopped.value) emit('close')
}

const closeButton = ref<HTMLButtonElement | null>(null)
function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') close()
}
onMounted(() => {
  document.addEventListener('keydown', onKey)
  closeButton.value?.focus()
})
onBeforeUnmount(() => document.removeEventListener('keydown', onKey))

// «Скачать всё заново» — подтверждение прямо в панели.
const confirming = ref(false)

const logFolderFailed = ref(false)
async function openLogFolder() {
  logFolderFailed.value = false
  try {
    await LogService.OpenLogFolder()
  } catch {
    logFolderFailed.value = true
  }
}
</script>

<template>
  <div class="backdrop" :class="{stopped}" @click="close"></div>
  <aside class="panel" role="dialog" aria-modal="true" aria-labelledby="settings-title">
    <div class="head">
      <h2 id="settings-title" class="label">Настройки</h2>
      <button ref="closeButton" type="button" class="close" aria-label="Закрыть" :disabled="removing || stopped" @click="close">
        <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
          <path d="M2 2l8 8M10 2l-8 8" stroke="var(--fg)" stroke-width="1.6" />
        </svg>
      </button>
    </div>

    <section v-if="confirmRemoval || removalOnly" class="block">
      <span class="label">Удалить все данные Fireball?</span>
      <p v-if="removalError" class="note neg" role="alert">{{ removalError }}</p>
      <button v-if="stopped" type="button" class="action" @click="quit">Закрыть приложение</button>
      <template v-else>
        <p class="note">С этого компьютера будут удалены история всех счетов, цели, настройки, логи и сохранённый токен. Приложение закроется. Отменить удаление нельзя.</p>
        <p class="note muted">Счета и токен у брокера сохранятся.</p>
        <span class="actions">
          <button type="button" class="action neg" :disabled="removing || syncStatus?.running" @click="removeData">{{ removing ? 'Удаляю…' : 'Удалить данные' }}</button>
          <button type="button" class="action" :disabled="removing" @click="close">Отмена</button>
        </span>
      </template>
    </section>
    <template v-else>
      <section class="block">
        <span class="label">Токен</span>
        <span v-if="syncStatus?.result === 'unauthorized'" class="value neg">Не принят</span>
        <span v-else class="value">Подключён</span>
        <button type="button" class="action" :disabled="syncStatus?.running" @click="emit('changeToken')">Сменить токен</button>
      </section>

      <section class="block">
        <span class="label">Данные</span>
        <span class="value">
          <template v-if="syncStatus?.running">Обновляю…</template>
          <template v-else-if="syncStatus?.syncedAt">Обновлено {{ dateTime(syncStatus.syncedAt) }}</template>
          <template v-else>Ещё не обновлялись</template>
        </span>
        <template v-if="confirming">
          <p class="note">Скачать всё заново? Это может занять время, особенно при большой истории операций. Не закрывайте окно до завершения.</p>
          <span class="actions">
            <button type="button" class="action strong" @click="emit('resync')">Скачать</button>
            <button type="button" class="action" @click="confirming = false">Отмена</button>
          </span>
        </template>
        <button v-else type="button" class="action" :disabled="syncStatus?.running" @click="confirming = true">
          Скачать всё заново
        </button>
        <p v-if="syncStatus?.result === 'error'" class="note muted">Последнее обновление не удалось: {{ syncStatus.error }}</p>
      </section>

      <section class="block">
        <span class="label">Лог</span>
        <button type="button" class="action" @click="openLogFolder">Открыть папку с логом</button>
        <p class="note muted">Если что-то не работает, пришлите файл fireball.log разработчику.</p>
        <p v-if="logFolderFailed" class="note neg">Не удалось открыть папку.</p>
      </section>
      <section class="block">
        <button type="button" class="action neg" :disabled="syncStatus?.running" @click="confirmRemoval = true">Удалить все данные Fireball</button>
      </section>
    </template>
    <section v-if="!removing && !stopped && !confirmRemoval" class="block">
      <span class="label">Приложение</span>
      <button type="button" class="action" @click="emit('checkUpdates')">Проверить обновления</button>
    </section>
    <div class="rest"></div>
  </aside>
</template>

<style scoped>
.backdrop {
  position: fixed;
  inset: 0;
  z-index: 95;
  background: rgba(0, 0, 0, .45);
}
.backdrop.stopped {
  background: var(--bg);
}
.panel {
  overflow-y: auto;
  position: fixed;
  top: 0;
  right: 0;
  bottom: 0;
  z-index: 96;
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
