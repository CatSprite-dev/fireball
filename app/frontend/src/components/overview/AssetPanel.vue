<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {use} from 'echarts/core'
import {CanvasRenderer} from 'echarts/renderers'
import {BarChart, LineChart} from 'echarts/charts'
import {GridComponent, MarkLineComponent, TooltipComponent} from 'echarts/components'
import VChart from 'vue-echarts'
import {PortfolioService} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import type {Asset, Overview, Position} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import PeriodSwitch from './PeriodSwitch.vue'
import SecurityAvatar from '../SecurityAvatar.vue'
import {dataVersion, errorText} from '../../data'
import {day, range, rub, signedPercent, signedRub, tone} from '../../format'
import HelpMark from '../HelpMark.vue'
import {count, kindName, priceOption, PRICE_CHART_HEIGHT, valueOption, type Theme} from './assetChart'
import {positionHelp} from '../../help'

use([CanvasRenderer, LineChart, BarChart, GridComponent, MarkLineComponent, TooltipComponent])

// Карточка бумаги справа: открывается из таблицы бумаг «Обзора», одна за раз, не закрывает таблицу:
// клик по другой строке меняет бумагу, клик мимо по месту, где ничего не нажимается, закрывает (closeOnClick). Период и счета — те же, что в «Обзоре» (v-model:period меняет общий).
// Цифры прибыли — из той же строки таблицы (position), графики и операции — PortfolioService.Asset.
// position null — строки бумаги нет в таблице: таблица ещё грузится или (missing) бумаги нет на выбранных счетах.
// left — левый край панели в пикселях окна: правая граница графика «Обзора»; null — не измерен, ширина своя.
const props = defineProps<{
  assetKey: string
  position: Position | null
  missing: boolean
  accountIDs: string[] | null
  overview: Overview | null
  accountsLabel: string
  left: number | null
}>()
const placement = computed(() => (props.left === null ? {} : {left: `${props.left}px`, width: 'auto'}))
const period = defineModel<string>('period', {required: true})
const emit = defineEmits<{close: []}>()

const asset = ref<Asset | null>(null)
const error = ref('')

// Ответы могут прийти не по порядку: показываем только последний. «Загружаю…» — только при смене бумаги
// (графики прежней бумаги под новым названием были бы неверны). При смене счетов или периода старые графики
// и операции остаются на месте приглушёнными (stale), при обновлении данных Go — как есть.
const loading = ref(false)
let request = 0
watch([() => props.assetKey, () => props.accountIDs, period, dataVersion], async ([key, ids, p], old) => {
  if (ids === null || dataVersion.value === 0) return
  const current = ++request
  if (!old || key !== old[0]) asset.value = null
  loading.value = !!old && (ids !== old[1] || p !== old[2])
  error.value = ''
  try {
    const result = await PortfolioService.Asset(ids, p, key)
    if (current === request) asset.value = result
  } catch (e) {
    if (current === request) error.value = errorText(e)
  } finally {
    if (current === request) loading.value = false
  }
}, {immediate: true})

// Средняя цена покупки: вложено / количество; у закрытой позиции её нет. Делим только для показа.
const average = computed(() => {
  const p = props.position
  if (!p || p.closed || Number(p.quantity) === 0) return ''
  return String(Number(p.invested) / Number(p.quantity))
})
// Цвета — из CSS-переменных, как у остального окна. Линия бумаги — оранжевая, как портфель на графиках;
// покупки — голубые, продажи — белые: зелёный и красный в окне только для результатов.
const css = getComputedStyle(document.documentElement)
const color = (name: string) => css.getPropertyValue(name).trim()
const theme: Theme = {fg: color('--fg'), muted: color('--muted'), dim: color('--dim'), line: color('--line'), panel: color('--panel'), me: color('--me'), bench: color('--bench')}

// Ширина графика цены: от неё зависит, складываются сделки по дням, неделям или месяцам.
const priceBox = ref<HTMLElement | null>(null)
const priceWidth = ref(0)
const boxObserver = new ResizeObserver(entries => (priceWidth.value = entries[0]?.contentRect.width ?? 0))
watch(priceBox, (el, old) => {
  if (old) boxObserver.unobserve(old)
  if (el) boxObserver.observe(el)
})
onBeforeUnmount(() => boxObserver.disconnect())

const priceChart = computed(() => priceOption(asset.value, priceWidth.value, theme))
const valueChart = computed(() => valueOption(asset.value, theme))
// Подсказки графиков; подсказки цифр бумаги — общие с таблицей бумаг (positionHelp).
const priceHelp =
  'Цена одной бумаги без НКД. Яркая линия: бумага была у вас, тусклая: не было. Столбики внизу: покупки вверх, ' +
  'продажи вниз, чем выше, тем больше сумма. На длинном периоде один столбик собирает неделю или месяц.'
const valueHelp = 'Сколько стоили ваши бумаги на конец каждого дня. Ноль, когда их не было.'

// Клик мимо панели закрывает её, если он не по интерактивному элементу: кнопке, полю, ссылке, строке бумаги
// (у неё tabindex), знаку «?», пункту меню или внутрь открытого выпадающего списка (рядом с кнопкой
// aria-expanded="true"). Клик, которым закрывают открытое меню или окно поверх (aria-modal), панель не закрывает.
// Открытое меню — кнопка с aria-haspopup и aria-expanded="true": у кнопок сворачивания групп таблицы aria-expanded
// без aria-haspopup, и они раскрыты всегда, так что по одному aria-expanded меню не отличить.
const openMenu = '[aria-haspopup][aria-expanded="true"]'
const panel = ref<HTMLElement | null>(null)
const interactive = [
  'a[href]', 'button', 'input', 'select', 'textarea', 'label', 'summary', '[contenteditable="true"]',
  '[tabindex]:not([tabindex="-1"])', '[role="button"]', '[role="menu"]', '[role="menuitem"]', '[role="menuitemradio"]',
  '[role="option"]', '[role="tooltip"]', `:has(> ${openMenu})`,
].join(', ')
let menuOpen = false
function notePress() {
  menuOpen = document.querySelector(`${openMenu}, [aria-modal="true"]`) !== null
}
function closeOnClick(e: MouseEvent) {
  const target = e.target
  if (menuOpen || !(target instanceof Element) || panel.value?.contains(target) || target.closest(interactive)) return
  // Мышью выделили текст: это выделение, а не клик мимо.
  if (!(document.getSelection()?.isCollapsed ?? true)) return
  emit('close')
}

const closeButton = ref<HTMLButtonElement | null>(null)
function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') emit('close')
}
onMounted(() => {
  document.addEventListener('keydown', onKey)
  document.addEventListener('pointerdown', notePress, true)
  document.addEventListener('click', closeOnClick)
  closeButton.value?.focus()
})
onBeforeUnmount(() => {
  document.removeEventListener('keydown', onKey)
  document.removeEventListener('pointerdown', notePress, true)
  document.removeEventListener('click', closeOnClick)
})
</script>

<template>
  <aside ref="panel" class="panel" :style="placement" aria-labelledby="asset-title">
    <div class="head">
      <div class="title">
        <SecurityAvatar v-if="position" :logo="position.logo" :name="position.name" :ticker="position.ticker" :color="position.color" />
        <h2 id="asset-title" class="data">{{ position ? position.name || position.ticker : assetKey }}</h2>
        <span v-if="position?.name && position.ticker" class="ticker muted data">{{ position.ticker }}</span>
      </div>
      <button ref="closeButton" type="button" class="close" aria-label="Закрыть" @click="emit('close')">
        <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
          <path d="M2 2l8 8M10 2l-8 8" stroke="var(--fg)" stroke-width="1.6" />
        </svg>
      </button>
    </div>

    <div class="block">
      <span class="label">Период</span>
      <PeriodSwitch v-model="period" short />
      <span class="note muted">
        <template v-if="overview">{{ range(overview.from, overview.asOf) }}</template><template v-if="overview && accountsLabel"> · </template>{{ accountsLabel }}
      </span>
    </div>

    <p v-if="missing" class="block last muted">На выбранных счетах этой бумаги нет</p>

    <template v-if="position">
      <div class="block facts data" :class="{stale: loading}">
        <div class="fact">
          <span class="label">Количество <HelpMark :text="positionHelp.quantity" /></span>
          <span class="number data">{{ count(position.quantity) }}</span>
        </div>
        <div class="fact">
          <span class="label">Стоимость, ₽ <HelpMark :text="positionHelp.value" /></span>
          <span class="number data">{{ rub(position.value) }}</span>
        </div>
        <div v-if="average" class="fact">
          <span class="label">Средняя цена, ₽ <HelpMark :text="positionHelp.average" /></span>
          <span class="number data">{{ rub(average) }}</span>
        </div>
      </div>

      <div class="block data" :class="{stale: loading}">
        <span class="label">Прибыль за период <HelpMark :text="positionHelp.profit" /></span>
        <span class="big data" :class="tone(position.profit)">{{ signedRub(position.profit) }} ₽</span>
        <!-- Таблица, а не dl: при копировании подпись и цифра идут в одной строке через табуляцию. -->
        <table class="parts">
          <tbody>
            <tr><td>Бумажная <HelpMark :text="positionHelp.paper" /></td><td :class="tone(position.paper)">{{ signedRub(position.paper) }} ₽</td></tr>
            <tr><td>Зафиксировано <HelpMark :text="positionHelp.realized" /></td><td :class="tone(position.realized)">{{ signedRub(position.realized) }} ₽</td></tr>
            <tr><td>Выплаты <HelpMark :text="positionHelp.income" /></td><td>{{ rub(position.income) }} ₽</td></tr>
            <tr><td>ROI <HelpMark :text="positionHelp.roi" /></td><td :class="tone(position.roi)">{{ position.roi ? signedPercent(position.roi, '\u00a0%') : '—' }}</td></tr>
            <tr><td>TWR <HelpMark :text="positionHelp.twr" /></td><td :class="tone(position.twr)">{{ position.twr ? signedPercent(position.twr, '\u00a0%') : '—' }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>

    <template v-if="missing"></template>
    <p v-else-if="error" class="block error">{{ error }}</p>
    <p v-else-if="!asset" class="block muted">Загружаю…</p>
    <template v-else>
      <div class="block" :class="{stale: loading}">
        <span class="label">Цена, ₽ <HelpMark :text="priceHelp" /></span>
        <div class="legend">
          <span class="legend-item"><span class="swatch"></span>Бумага у вас</span>
          <span class="legend-item"><span class="swatch dim"></span>Бумаги не было</span>
          <span class="legend-item"><span class="bar up" :style="{background: theme.bench}"></span>Покупки</span>
          <span class="legend-item"><span class="bar down" :style="{background: theme.fg}"></span>Продажи</span>
        </div>
        <div ref="priceBox">
          <VChart class="chart" :style="{height: `${PRICE_CHART_HEIGHT}px`}" :init-options="{locale: 'RU'}" :option="priceChart" :update-options="{notMerge: true}" autoresize />
        </div>
      </div>

      <div class="block" :class="{stale: loading}">
        <span class="label">Стоимость позиции, ₽ <HelpMark :text="valueHelp" /></span>
        <VChart class="chart" :init-options="{locale: 'RU'}" :option="valueChart" :update-options="{notMerge: true}" autoresize />
      </div>

      <div class="block last" :class="{stale: loading}">
        <span class="label">Операции · {{ asset.operations?.length ?? 0 }}</span>
        <p v-if="!asset.operations?.length" class="muted empty">За период операций не было</p>
        <table v-else>
          <thead>
            <tr>
              <th>Дата</th>
              <th>Операция</th>
              <th class="num">Кол-во</th>
              <th class="num">Цена</th>
              <th class="num">Сумма, ₽</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(o, i) in asset.operations" :key="i">
              <td>{{ day(o.date) }}</td>
              <td>
                {{ kindName(o.kind) }}
                <span class="account muted">{{ o.account }}</span>
              </td>
              <td class="num">{{ count(o.quantity) }}</td>
              <td class="num">{{ o.price ? rub(o.price) : '' }}</td>
              <td class="num">
                {{ signedRub(o.amount) }}
                <span v-if="o.nkd" class="account muted">НКД {{ rub(o.nkd) }}</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>
  </aside>
</template>

<style scoped>
.panel {
  position: fixed;
  top: 0;
  right: 0;
  bottom: 0;
  z-index: 45;
  width: min(480px, 100%);
  display: flex;
  flex-direction: column;
  gap: 1px;
  overflow-y: auto;
  background: var(--line);
  border-left: 1px solid var(--line);
  box-shadow: -16px 0 40px rgba(0, 0, 0, .35);
  --wails-draggable: no-drag;
}
.head {
  position: sticky;
  top: 0;
  z-index: 1;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  min-height: 56px;
  padding: 0 12px 0 16px;
  background: var(--panel);
}
.title {
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 10px;
}
h2 {
  margin: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 16px;
  font-weight: 600;
}
.ticker {
  font-size: 12px;
}
.close {
  flex: none;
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
  gap: 8px;
  margin: 0;
  padding: 12px 16px;
  background: var(--panel);
}
.block.last {
  flex: 1;
}
.facts {
  flex-direction: row;
  flex-wrap: wrap;
  gap: 8px 24px;
}
.fact {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.number {
  font-family: var(--cond);
  font-size: 18px;
  font-weight: 600;
}
.big {
  font-family: var(--cond);
  font-size: 28px;
  font-weight: 600;
  line-height: 1;
}
.parts td {
  padding: 2px 0;
  border: 0;
  font-family: var(--cond);
  font-size: 15px;
  text-align: right;
}
.parts td:first-child {
  color: var(--muted);
  font-family: var(--sans);
  font-size: 14px;
  text-align: left;
}
.note {
  font-size: 12px;
}
.legend {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 16px;
  font-size: 12px;
  color: var(--muted);
}
.legend-item {
  display: flex;
  align-items: center;
  gap: 6px;
}
.swatch {
  display: inline-block;
  width: 16px;
  border-top: 2px solid var(--me);
}
.swatch.dim {
  opacity: .3;
}
.bar {
  display: inline-block;
  width: 4px;
  height: 10px;
}
.bar.up {
  align-self: flex-start;
}
.bar.down {
  align-self: flex-end;
}
.chart {
  height: 200px;
}
.error {
  color: var(--neg);
}
.empty {
  margin: 0;
}
table {
  width: 100%;
  border-collapse: collapse;
}
th, td {
  padding: 6px 6px;
  text-align: left;
  vertical-align: top;
  font-weight: inherit;
  white-space: nowrap;
}
th {
  color: var(--muted);
  font-family: var(--cond);
  font-size: 11px;
  font-weight: 600;
  letter-spacing: .06em;
  text-transform: uppercase;
  border-bottom: 1px solid var(--line);
}
td {
  font-family: var(--cond);
  font-size: 14px;
  border-bottom: 1px solid var(--dim);
}
th:first-child, td:first-child {
  padding-left: 0;
}
th:last-child, td:last-child {
  padding-right: 0;
}
.num {
  text-align: right;
}
.account {
  display: block;
  font-size: 12px;
}
</style>
