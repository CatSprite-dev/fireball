<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, ref, watch, type Ref} from 'vue'
import {PortfolioService} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import type {Comparison, Metrics, Overview, PositionTable, ValueChart} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import SummaryCards from './SummaryCards.vue'
import PerformanceCards from './PerformanceCards.vue'
import PortfolioCharts from './PortfolioCharts.vue'
import type {ChartMode} from './chartMode'
import PositionsTable from './PositionsTable.vue'
import MoreMetrics from './MoreMetrics.vue'
import AssetPanel from './AssetPanel.vue'
import {dataVersion, errorText} from '../../data'
import {range} from '../../format'
import {periodName} from '../../periods'

// Счета и период выбираются в шапке. null — счета ещё не загружены, выбора пока нет.
// Период меняет и панель «Другие показатели»: значение одно, общее с шапкой (v-model:period).
// accountsLabel — выбор счетов словами, как на кнопке «Счета».
const props = defineProps<{accountIDs: string[] | null; accountsLabel: string}>()
const period = defineModel<string>('period', {required: true})
const emit = defineEmits<{asOf: [day: string]}>()

// Индекс для сравнения: выбирается над графиком, живёт здесь — вместе с остальным состоянием обзора.
// От него зависит только сравнение (Comparison); стоимость и «Другие показатели» — нет.
const index = ref('MCFTR')

const overview = ref<Overview | null>(null)
const overviewError = ref('')

const value = ref<ValueChart | null>(null)
const valueError = ref('')

const metrics = ref<Metrics | null>(null)
const more = ref(false)

const comparison = ref<Comparison | null>(null)
const comparisonError = ref('')

// Карточка бумаги: ключ открытой (пусто — закрыта) и её строка из таблицы бумаг, чтобы цифры совпадали с таблицей.
const assetKey = ref('')
const positions = ref<PositionTable | null>(null)
const assetRow = computed(() => positions.value?.positions?.find(p => p.key === assetKey.value) ?? null)
// Таблица пришла, а строки бумаги в ней нет: на выбранных счетах её нет.
const assetMissing = computed(() => positions.value !== null && assetRow.value === null)
// Клик по строке открытой бумаги закрывает карточку, по другой бумаге открывает её.
function selectAsset(key: string) {
  assetKey.value = assetKey.value === key ? '' : key
}

// Левый край карточки — правая граница графика в блоке графика (сетка .chart-block): панель фиксированная,
// поэтому край берётся из самой сетки, по размеру колонки графика, и обновляется при каждом её изменении.
const chartBlock = ref<HTMLElement | null>(null)
const chartEdge = ref<number | null>(null)
const measure = () => {
  const column = chartBlock.value?.firstElementChild
  chartEdge.value = column ? column.getBoundingClientRect().right : null
}
const observer = new ResizeObserver(measure)
onMounted(() => {
  const column = chartBlock.value?.firstElementChild
  if (column) observer.observe(column)
  measure()
})
onBeforeUnmount(() => observer.disconnect())

// Режим графика: от него зависит, что показывает панель справа.
const mode = ref<ChartMode>('shadowTrades')

// Старые цифры не сбрасываются никогда: при смене счетов, периода или индекса они остаются на месте
// приглушёнными (stale), пока не придут новые, а при обновлении данных Go — без приглушения. Так страница
// не перерисовывается, прокрутка, группы, сортировка, колонки и открытая карточка сохраняются.
// Сколько запросов после смены выбора ещё не вернулось: пока не 0, сводка, графики и «Другие показатели» приглушены.
const pending = ref(0)
const stale = computed(() => pending.value > 0)
function changedChoice(now: unknown[], old: unknown[] | undefined): boolean {
  return !old || now.some((v, i) => v !== old[i])
}

// Один запрос окна: показывает только последний ответ (ответы могут прийти не по порядку,
// если выбор меняют быстро); dataVersion в источниках — запрос повторяется, когда Go собрал новый снимок.
function request<T>(
  sources: () => unknown[],
  load: (choice: unknown[]) => Promise<T>,
  result: Ref<T | null>,
  error: Ref<string> | null,
  done?: (r: T) => void,
) {
  let current = 0
  watch([sources, dataVersion], async ([choice], old) => {
    const ids = choice[0]
    if (ids === null || dataVersion.value === 0) return
    const n = ++current
    const changed = changedChoice(choice, old?.[0])
    if (changed) pending.value++
    if (error) error.value = ''
    try {
      const r = await load(choice)
      if (n !== current) return
      result.value = r
      done?.(r)
    } catch (e) {
      if (n === current && error) error.value = errorText(e)
    } finally {
      if (changed) pending.value--
    }
  }, {immediate: true})
}

request(() => [props.accountIDs, period.value], ([ids, p]) => PortfolioService.Overview(ids as string[], p as string), overview, overviewError,
  r => emit('asOf', r.asOf))
request(() => [props.accountIDs, period.value], ([ids, p]) => PortfolioService.Value(ids as string[], p as string), value, valueError)
request(() => [props.accountIDs, period.value], ([ids, p]) => PortfolioService.Metrics(ids as string[], p as string), metrics, null)
request(() => [props.accountIDs, period.value, index.value], ([ids, p, i]) => PortfolioService.Comparison(ids as string[], p as string, i as string),
  comparison, comparisonError)
</script>

<template>
  <div class="page">
    <p class="period-line">
      <span class="label">Период</span>
      <span>
        <span class="strong">{{ periodName(period) }}<template v-if="overview"> · {{ range(overview.from, overview.asOf) }}</template></span>
        <span v-if="accountsLabel" class="muted"> · {{ accountsLabel }}</span>
      </span>
    </p>
    <div :class="{stale}"><SummaryCards :overview="overview" :error="overviewError" :period="period" /></div>

    <section ref="chartBlock" class="chart-block" :class="{stale}" aria-label="График">
      <PortfolioCharts
        v-model:mode="mode"
        v-model:index="index"
        :value="value"
        :valueError="valueError"
        :comparison="comparison"
        :comparisonError="comparisonError"
      />
      <PerformanceCards
        :mode="mode"
        :value="value"
        :valueError="valueError"
        :comparison="comparison"
        :comparisonError="comparisonError"
        :overview="overview"
        :index="index"
        @more="more = true"
      />
    </section>

    <PositionsTable :accountIDs="accountIDs" :period="period" :selected="assetKey" @select="selectAsset" @table="positions = $event" />

    <AssetPanel
      v-if="assetKey"
      v-model:period="period"
      :assetKey="assetKey"
      :position="assetRow"
      :missing="assetMissing"
      :left="chartEdge"
      :accountIDs="accountIDs"
      :overview="overview"
      :accountsLabel="accountsLabel"
      @close="assetKey = ''"
    />

    <MoreMetrics v-if="more" v-model:period="period" :stale="stale" :metrics="metrics" :overview="overview" :accountsLabel="accountsLabel" @close="more = false" />
  </div>
</template>

<style scoped>
.page {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.period-line {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 4px 10px;
  margin: 0;
}
.strong {
  font-weight: 600;
}
.chart-block {
  display: grid;
  grid-template-columns: minmax(0, 2.05fr) minmax(0, 1fr);
  gap: 1px;
  background: var(--line);
  border: 1px solid var(--line);
}
</style>
