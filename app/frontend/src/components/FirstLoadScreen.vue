<script setup lang="ts">
import {computed, ref} from 'vue'
import {PortfolioService} from '../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import {errorText, syncStatus} from '../data'
import {syncFailure} from '../sync'
import CoverScreen from './CoverScreen.vue'

// Заглушка на всё окно при первой загрузке: данных ещё нет, обновление идёт или не удалось.
// Исчезает, когда придут данные (App). Не удалось — причина и «Повторить» (обычное обновление);
// брокер не принял токен — вместо «Повторить» changeToken: тот же ввод токена, что у полосы в App.
const emit = defineEmits<{changeToken: []}>()

const retryError = ref('')
const unauthorized = computed(() => !retryError.value && syncStatus.value?.result === 'unauthorized')

const failure = computed(() => {
  const st = syncStatus.value
  if (!st || st.running) return ''
  return retryError.value || syncFailure(st)
})

async function retry() {
  retryError.value = ''
  try {
    await PortfolioService.Refresh()
  } catch (e) {
    retryError.value = `Не удалось скачать: ${errorText(e)}.`
  }
}
</script>

<template>
  <CoverScreen title="Загружаю данные брокера…" :failure="failure">
    <template #actions>
      <button v-if="unauthorized" type="button" class="action strong" @click="emit('changeToken')">Ввести новый токен</button>
      <button v-else type="button" class="action strong" @click="retry">Повторить</button>
    </template>
  </CoverScreen>
</template>
