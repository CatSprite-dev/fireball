<script setup lang="ts">
import {ref, watch} from 'vue'
import {PortfolioService} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import type {Charts, Overview, Performance} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import SummaryCards from './SummaryCards.vue'
import PerformanceCards from './PerformanceCards.vue'
import PortfolioCharts from './PortfolioCharts.vue'
import type {ChartMode} from './chartMode'
import PositionsTable from './PositionsTable.vue'
import MoreMetrics from './MoreMetrics.vue'
import {dataVersion, errorText} from '../../data'

// Счета и период выбираются в шапке. null — счета ещё не загружены, выбора пока нет.
const props = defineProps<{accountIDs: string[] | null; period: string}>()
const emit = defineEmits<{asOf: [day: string]}>()

// Индекс для сравнения: выбирается в панели справа, живёт здесь — вместе с остальным состоянием обзора.
const index = ref('MCFTR')

const performance = ref<Performance | null>(null)
const performanceError = ref('')
const more = ref(false)

const overview = ref<Overview | null>(null)
const overviewError = ref('')

// Режим графика: от него зависит, что показывает панель справа.
const mode = ref<ChartMode>('shadowTrades')
const charts = ref<Charts | null>(null)
const chartsError = ref('')

// Ответы могут прийти не по порядку, если выбор меняют быстро: показываем только последний запрос.
// dataVersion в источниках — запросы повторяются, когда Go собрал новый снимок данных; 0 — снимка ещё нет.
let request = 0
let chartsRequest = 0

// Пока Go обновляет данные, окно показывает старые цифры: сброс в «Загружаю…» — только при смене счетов или периода.
function changedChoice(now: unknown[], old: unknown[] | undefined): boolean {
  return !old || now.some((v, i) => v !== old[i])
}
let overviewRequest = 0

watch([() => props.accountIDs, () => props.period, dataVersion], async ([ids, p], old) => {
  if (ids === null || dataVersion.value === 0) return
  const current = ++overviewRequest
  if (changedChoice([ids, p], old)) overview.value = null
  overviewError.value = ''
  try {
    const result = await PortfolioService.Overview(ids, p)
    if (current === overviewRequest) {
      overview.value = result
      emit('asOf', result.asOf)
    }
  } catch (e) {
    if (current === overviewRequest) overviewError.value = errorText(e)
  }
}, {immediate: true})

watch([() => props.accountIDs, () => props.period, index, dataVersion], async ([ids, p, i], old) => {
  if (ids === null || dataVersion.value === 0) return
  const current = ++chartsRequest
  if (changedChoice([ids, p, i], old)) charts.value = null
  chartsError.value = ''
  try {
    const result = await PortfolioService.Charts(ids, p, i)
    if (current === chartsRequest) charts.value = result
  } catch (e) {
    if (current === chartsRequest) chartsError.value = errorText(e)
  }
}, {immediate: true})

watch([() => props.accountIDs, () => props.period, index, dataVersion], async ([ids, p, i], old) => {
  if (ids === null || dataVersion.value === 0) return
  const current = ++request
  if (changedChoice([ids, p, i], old)) performance.value = null
  performanceError.value = ''
  try {
    const result = await PortfolioService.Performance(ids, p, i)
    if (current === request) performance.value = result
  } catch (e) {
    if (current === request) performanceError.value = errorText(e)
  }
}, {immediate: true})
</script>

<template>
  <div class="page">
    <SummaryCards :overview="overview" :error="overviewError" :period="period" />

    <section class="chart-block" aria-label="График">
      <PortfolioCharts v-model:mode="mode" :charts="charts" :error="chartsError" :index="index" :performance="performance" />
      <PerformanceCards
        :mode="mode"
        :charts="charts"
        :overview="overview"
        v-model:index="index"
        :performance="performance"
        :error="performanceError"
        @more="more = true"
      />
    </section>

    <PositionsTable :accountIDs="accountIDs" :period="period" />

    <MoreMetrics v-if="more" :performance="performance" @close="more = false" />
  </div>
</template>

<style scoped>
.page {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.chart-block {
  display: grid;
  grid-template-columns: minmax(0, 2.05fr) minmax(0, 1fr);
  gap: 1px;
  background: var(--line);
  border: 1px solid var(--line);
}
</style>
