<script setup lang="ts">
import {onMounted, ref, watch} from 'vue'
import {PortfolioService} from '../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import type {SyncStatus} from '../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import {errorText, loadSyncStatus, syncStatus} from '../data'

// Заглушка на всё окно на время «Скачать всё заново»: Go скачивает всё во временную базу, прежние
// данные не видны, по окну ходить нельзя. Удачно — done, данные новые. Ошибка — текст и «Повторить» /
// «Закрыть»: рабочая база не тронута, после «Закрыть» окно показывает прежние данные.
const emit = defineEmits<{done: []}>()

// Почему не удалось — первая фраза текста на заглушке; пусто — скачивание идёт.
const failure = ref('')
// Ждём конца перекачки: false — до её запуска и после итога.
let waiting = false

async function start() {
  failure.value = ''
  waiting = false
  try {
    if (!(await PortfolioService.ResyncAll())) {
      failure.value = 'Не удалось скачать: обновление уже идёт, попробуйте после него.'
      return
    }
  } catch (e) {
    failure.value = `Не удалось скачать: ${errorText(e)}.`
    return
  }
  // Состояние, запрошенное после запуска: в syncStatus мог лежать итог прошлого обновления.
  await loadSyncStatus()
  waiting = true
  check()
}

function check() {
  const st = syncStatus.value
  if (!waiting || !st || st.running) return
  waiting = false
  if (st.result === 'ok') emit('done')
  else failure.value = reason(st)
}

// Подробности ошибки шага человеку не показываются: Go пишет их в лог.
function reason(st: SyncStatus): string {
  switch (st.result) {
    case 'offline':
      return 'Не удалось скачать: нет связи с брокером.'
    case 'unauthorized':
      return 'Не удалось скачать: брокер не принял токен.'
  }
  return 'Брокер ответил ошибкой, попробуйте позже.'
}

watch(syncStatus, check)
onMounted(start)
</script>

<template>
  <div class="screen" role="alertdialog" aria-modal="true" aria-labelledby="resync-text">
    <div class="card">
      <template v-if="failure">
        <p id="resync-text" role="alert">{{ failure }} Данные остались прежними.</p>
        <span class="actions">
          <button type="button" class="action strong" @click="start">Повторить</button>
          <button type="button" class="action" @click="emit('done')">Закрыть</button>
        </span>
      </template>
      <template v-else>
        <p id="resync-text" aria-live="polite">Скачиваю всё заново…</p>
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
p {
  margin: 0;
  font-size: 15px;
  line-height: 1.5;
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
</style>
