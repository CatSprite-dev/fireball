<script setup lang="ts">
import {onMounted, ref, watch} from 'vue'
import {PortfolioService} from '../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import {errorText, loadSyncStatus, syncStatus} from '../data'
import {syncFailure} from '../sync'
import CoverScreen from './CoverScreen.vue'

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
  else failure.value = syncFailure(st)
}

watch(syncStatus, check)
onMounted(start)
</script>

<template>
  <CoverScreen title="Скачиваю всё заново…" :failure="failure && `${failure} Данные остались прежними.`">
    <template #actions>
      <button type="button" class="action strong" @click="start">Повторить</button>
      <button type="button" class="action" @click="emit('done')">Закрыть</button>
    </template>
  </CoverScreen>
</template>
