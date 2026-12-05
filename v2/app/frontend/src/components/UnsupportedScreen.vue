<script setup lang="ts">
import {computed} from 'vue'
import {PortfolioService} from '../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import {syncStatus} from '../data'
import CoverScreen from './CoverScreen.vue'

// Заглушка на всё окно: в базе есть операции, которые Fireball пока не умеет считать (SyncStatus.unsupported).
// Расчёты остановлены, данных у окна нет. Исчезает, когда очередное обновление соберёт данные без таких
// операций (App). settings — открыть настройки: смена токена и «Скачать всё заново».
const emit = defineEmits<{settings: []}>()

// Почему операцию не посчитать (load.Reason* в Go).
const reasons: Record<string, string> = {
  unknown_type: 'незнакомый тип операции',
  no_instrument: 'в операции нет бумаги',
  delivery: 'поставка по фьючерсу без базового актива',
}

const groups = computed(() => syncStatus.value?.unsupported ?? [])
const running = computed(() => !!syncStatus.value?.running)

// Тип из API без общей приставки: OPERATION_TYPE_INPUT_SECURITIES → INPUT_SECURITIES.
function typeName(type: string): string {
  return type.replace(/^OPERATION_TYPE_/, '')
}

function times(n: number): string {
  const mod10 = n % 10
  const mod100 = n % 100
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return `${n} раза`
  return `${n} раз`
}

function refresh() {
  PortfolioService.Refresh().catch(() => {})
}
</script>

<template>
  <CoverScreen title="" failure="На счёте есть операции, которые Fireball пока не умеет считать" wide>
    <template #details>
      <p class="muted">Чтобы не показывать неверные цифры, расчёты остановлены.</p>
      <ul class="list">
        <li v-for="g in groups" :key="g.type">
          <span class="type">{{ typeName(g.type) }}</span>
          <span v-if="g.name">{{ g.name }}</span>
          <span class="muted">
            {{ times(g.count) }}, {{ (g.accounts ?? []).join(', ') }}<template v-if="reasons[g.reason]">; {{ reasons[g.reason] }}</template>
          </span>
        </li>
      </ul>
    </template>
    <template #actions>
      <button type="button" class="action strong" :disabled="running" @click="refresh">{{ running ? 'Обновляю…' : 'Обновить' }}</button>
      <button type="button" class="action" @click="emit('settings')">Настройки</button>
    </template>
  </CoverScreen>
</template>

<style scoped>
.list {
  width: 100%;
  margin: 0;
  padding: 0;
  list-style: none;
  border-top: 1px solid var(--line);
}
.list li {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 10px 0;
  border-bottom: 1px solid var(--line);
  font-size: 14px;
}
.type {
  font-family: var(--cond);
  font-weight: 600;
  word-break: break-all;
}
</style>
