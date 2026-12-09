<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, reactive, ref, watch} from 'vue'
import {PortfolioService} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import type {Position, PositionTable} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import HelpMark from '../HelpMark.vue'
import SecurityAvatar from '../SecurityAvatar.vue'
import {rub, signedPercent, signedRub, tone} from '../../format'
import {currencySign} from '../../currency'
import {dataVersion, errorText} from '../../data'
import {positionHelp} from '../../help'
import {vTip} from '../../tip'

// selected — ключ бумаги, чья карточка открыта: её строка подсвечена. Клик по строке бумаги (акции,
// облигации, фонда) — select (открыть или закрыть решает OverviewPage); table — таблица после каждого ответа, из неё карточка берёт цифры строки.
const props = defineProps<{accountIDs: string[] | null; period: string; selected: string}>()
const emit = defineEmits<{select: [key: string]; table: [table: PositionTable | null]}>()

type ColumnKey = 'ticker' | 'quantity' | 'average' | 'price' | 'value' | 'invested' | 'paper' | 'realized' | 'income' | 'profit' | 'roi' | 'twr' | 'share'
type TotalKey = 'value' | 'invested' | 'paper' | 'realized' | 'income' | 'profit' | 'roi' | 'twr'
// Как показывать число в строке бумаги: count — количество, money — рубли, signed — рубли со знаком
// и цветом, percent — проценты со знаком и цветом, share — доля с полоской.
type Format = 'count' | 'money' | 'signed' | 'percent' | 'share'
// Колонка таблицы. on — видна при первом запуске; total — есть итог в строках групп и «Итого»
// (поле с тем же ключом у группы); strong — жирным; muted: always — всегда приглушена, zero — когда 0;
// open — число только у открытых позиций видов openKinds, у остальных строк ячейка пустая.
type Column = {
  key: ColumnKey
  title: string
  tip: string
  format?: Format
  on?: boolean
  total?: boolean
  strong?: boolean
  muted?: 'always' | 'zero'
  open?: string[]
}

// Все колонки по порядку, одно место: новая колонка добавляется сюда строкой.
// «Бумага» видна всегда, в выборе колонок её нет.
// Количество — у бумаг, фьючерсов и опционов; средняя цена и цена из Go приходят только у бумаг.
const quantityKinds = ['share', 'bond', 'etf', 'futures', 'option']
const columns: Column[] = [
  {key: 'ticker', title: 'Бумага', tip: positionHelp.ticker},
  {key: 'quantity', title: 'Количество', tip: positionHelp.quantity, format: 'count', on: true, muted: 'always', open: quantityKinds},
  {key: 'average', title: 'Средняя цена, ₽', tip: positionHelp.average, format: 'money', on: true, muted: 'always', open: ['share', 'bond', 'etf']},
  {key: 'price', title: 'Цена, ₽', tip: positionHelp.price, format: 'money', on: true, open: ['share', 'bond', 'etf']},
  {key: 'value', title: 'Стоимость, ₽', tip: positionHelp.value, format: 'money', on: true, total: true, strong: true},
  {key: 'invested', title: 'Вложено, ₽', tip: positionHelp.invested, format: 'money', total: true, muted: 'always'},
  {key: 'paper', title: 'Бумажная, ₽', tip: positionHelp.paper, format: 'signed', total: true},
  {key: 'realized', title: 'Зафиксировано, ₽', tip: positionHelp.realized, format: 'signed', total: true},
  {key: 'income', title: 'Выплаты, ₽', tip: positionHelp.income, format: 'money', on: true, total: true, muted: 'zero'},
  {key: 'profit', title: 'Прибыль, ₽', tip: positionHelp.profit, format: 'signed', on: true, total: true, strong: true},
  {key: 'roi', title: 'ROI', tip: positionHelp.roi, format: 'percent', total: true},
  {key: 'twr', title: 'TWR', tip: positionHelp.twr, format: 'percent', total: true},
  {key: 'share', title: 'Доля', tip: positionHelp.share, format: 'share'},
]
const optional = columns.filter(c => c.key !== 'ticker')

// Выбор колонок запоминается в localStorage: список включённых ключей. Не прочиталось или не то
// внутри — набор по умолчанию; незнакомые ключи пропускаются, колонки не из списка выключены.
// v3: в набор по умолчанию добавились Количество, Средняя цена и Цена, прежний выбор не переносится.
const columnsStorage = 'positions.columns.v3'
function defaultColumns(): ColumnKey[] {
  return optional.filter(c => c.on).map(c => c.key)
}
function loadColumns(): ColumnKey[] {
  try {
    const raw = localStorage.getItem(columnsStorage)
    if (raw === null) return defaultColumns()
    const saved: unknown = JSON.parse(raw)
    if (!Array.isArray(saved)) return defaultColumns()
    return optional.filter(c => saved.includes(c.key)).map(c => c.key)
  } catch {
    return defaultColumns()
  }
}
const enabled = ref<ColumnKey[]>(loadColumns())
watch(enabled, keys => {
  try {
    localStorage.setItem(columnsStorage, JSON.stringify(keys))
  } catch {
    // Не запомнилось: выбор действует до закрытия окна.
  }
})
const shown = computed(() => columns.filter(c => c.key === 'ticker' || enabled.value.includes(c.key)))
// Ширина: «Бумага» по самому длинному названию, не шире 360px (обёртка .security-box), числовые колонки
// делят остальное поровну: их доли в сумме 100%, поэтому «Бумаге» достаётся только её содержимое.
// Число шире своей доли колонку не сжимает (nowrap). Числовых колонок нет — «Бумага» на всю ширину.
const numberWidth = computed(() => `${100 / Math.max(shown.value.length - 1, 1)}%`)

// Список колонок под кнопкой «Колонки»: закрывается кликом мимо и Escape.
const picking = ref(false)
const picker = ref<HTMLElement | null>(null)
function closeOutside(e: MouseEvent) {
  if (picking.value && picker.value && !picker.value.contains(e.target as Node)) picking.value = false
}
onMounted(() => document.addEventListener('mousedown', closeOutside))
onBeforeUnmount(() => document.removeEventListener('mousedown', closeOutside))

const groups = [
  {kind: 'etf', title: 'Фонды'},
  {kind: 'bond', title: 'Облигации'},
  {kind: 'share', title: 'Акции'},
  {kind: 'futures', title: 'Фьючерсы'},
  {kind: 'option', title: 'Опционы'},
  {kind: 'currency', title: 'Валюта'},
  {kind: 'other', title: 'Прочее'},
]
const open = reactive<Record<string, boolean>>(Object.fromEntries(groups.map(g => [g.kind, true])))

const showClosed = ref(false)
const noGroups = ref(false)

const table = ref<PositionTable | null>(null)
const error = ref('')
// Идёт запрос после смены счетов или периода: старая таблица остаётся на месте приглушённой (stale),
// строки, группы, сортировка и прокрутка не сбрасываются; новые строки подменяются на месте.
const loading = ref(false)
watch(table, t => emit('table', t))

// Карточка есть только у акций, облигаций и фондов.
const securityKinds = ['share', 'bond', 'etf']
function hasCard(p: Position): boolean {
  return securityKinds.includes(p.kind)
}
// Клик открывает или закрывает карточку; если мышью выделили текст в строке, это выделение, а не клик.
function openCard(p: Position) {
  if (hasCard(p) && (document.getSelection()?.isCollapsed ?? true)) emit('select', p.key)
}

// Ответы могут прийти не по порядку, если выбор меняют быстро: показываем только последний запрос.
let request = 0

watch([() => props.accountIDs, () => props.period, dataVersion], async ([ids, period], old) => {
  if (ids === null || dataVersion.value === 0) return
  const current = ++request
  // При обновлении данных Go старые строки видны как есть, при смене счетов или периода — приглушённые.
  loading.value = !old || ids !== old[0] || period !== old[1]
  error.value = ''
  try {
    const result = await PortfolioService.Positions(ids, period)
    if (current === request) table.value = result
  } catch (e) {
    if (current === request) error.value = errorText(e)
  } finally {
    if (current === request) loading.value = false
  }
}, {immediate: true})

// Сортировка: повторный клик по той же колонке меняет направление. Сортируется внутри групп.
// По умолчанию по стоимости, а если она скрыта, по бумаге.
const sortKey = ref<ColumnKey>('value')
const sortDesc = ref(true)
function sortBy(key: ColumnKey) {
  if (sortKey.value === key) {
    sortDesc.value = !sortDesc.value
  } else {
    sortKey.value = key
    sortDesc.value = key !== 'ticker'
  }
}
// Колонку, по которой сортировали, скрыли: сортировка по умолчанию.
watch(shown, cols => {
  if (cols.some(c => c.key === sortKey.value)) return
  sortKey.value = cols.some(c => c.key === 'value') ? 'value' : 'ticker'
  sortDesc.value = sortKey.value !== 'ticker'
}, {immediate: true})
function sortIcon(key: ColumnKey) {
  if (sortKey.value !== key) return ''
  return sortDesc.value ? '↓' : '↑'
}
function ariaSort(key: ColumnKey) {
  if (sortKey.value !== key) return 'none'
  return sortDesc.value ? 'descending' : 'ascending'
}

// Деньги приходят строкой; в число — только для показа и сортировки. Пустая ячейка меньше любого числа.
function sortValue(key: Exclude<ColumnKey, 'ticker'>, p: Position): number {
  const c = columns.find(c => c.key === key)
  const v = c ? cellValue(c, p) : ''
  return v === '' ? -Infinity : Number(v)
}
function compare(a: Position, b: Position): number {
  const key = sortKey.value
  const result = key === 'ticker'
    ? (a.name || a.ticker).localeCompare(b.name || b.ticker, 'ru')
    : sortValue(key, a) - sortValue(key, b)
  return sortDesc.value ? -result : result
}

// Закрытые позиции видны только с галочкой и только с движением в периоде (moved из Go):
// закрытая давно и без сделок, выплат, налогов и комиссий за период не показывается никогда.
const visible = computed(() =>
  (table.value?.positions ?? []).filter(p => !p.closed || (showClosed.value && p.moved)).sort(compare),
)
// Сколько закрытых с движением скрыто, когда галочка выключена: строка «Закрытые позиции» в «На уровне счёта».
const hiddenClosed = computed(() => (table.value?.positions ?? []).filter(p => p.closed && p.moved).length)

// Итоги групп и всей таблицы считает Go: окно деньги не складывает.
// Итог группы — по всем её позициям, вместе с закрытыми, даже когда они скрыты.
type Totals = Record<TotalKey, string>
const noTotals: Totals = {value: '', invested: '', paper: '', realized: '', income: '', profit: '', roi: '', twr: ''}
const grouped = computed(() => {
  if (noGroups.value) return [{kind: 'all', title: '', rows: visible.value, totals: noTotals}]
  return groups
    .map(g => {
      const total = table.value?.groups?.find(t => t.kind === g.kind)
      const rows = visible.value.filter(p => p.kind === g.kind)
      return {...g, rows, totals: total ?? noTotals}
    })
    .filter(g => g.rows.length > 0)
})
const tableTotals = computed<Totals>(() => {
  const t = table.value
  if (!t) return noTotals
  return {
    value: t.totalValue, invested: t.totalInvested, paper: t.totalPaper, realized: t.totalRealized, income: t.totalIncome, profit: t.totalProfit,
    roi: t.totalRoi, twr: t.totalTwr,
  }
})

// Число по формату колонки: количество, рубли, рубли со знаком, проценты со знаком и «%» у числа
// через неразрывный пробел («+7,47 %»). Пусто — прочерк.
function formatted(c: Column, v: string): string {
  switch (c.format) {
    case 'count':
      return count(v)
    case 'signed':
      return signedRub(v)
    case 'percent':
      return v ? signedPercent(v, '\u00a0%') : '—'
  }
  return rub(v)
}
// Цвет по знаку у signed и percent.
function signed(c: Column): boolean {
  return c.format === 'signed' || c.format === 'percent'
}

// Итог колонки в строке группы или «Итого». Без итога — пусто.
function totalText(c: Column, totals: Totals): string {
  return c.total ? formatted(c, totals[c.key as TotalKey]) : ''
}
function totalClass(c: Column, totals: Totals): string {
  return c.total && signed(c) ? tone(totals[c.key as TotalKey]) : ''
}

// Ячейка бумаги по формату колонки (кроме «Бумаги» и доли: у них своя разметка).
// Значение ячейки; у колонки с open — пусто у закрытых позиций и у видов не из open.
function applies(c: Column, p: Position): boolean {
  return !c.open || (!p.closed && c.open.includes(p.kind))
}
function cellValue(c: Column, p: Position): string {
  return applies(c, p) ? (p[c.key as Exclude<ColumnKey, 'ticker'>] as string) : ''
}
// Колонка к строке не относится — ячейка пустая; относится, но числа нет — прочерк.
function cellText(c: Column, p: Position): string {
  return applies(c, p) ? formatted(c, cellValue(c, p)) : ''
}
function cellClass(c: Column, p: Position): string[] {
  const v = cellValue(c, p)
  const result: string[] = []
  if (c.strong) result.push('strong')
  if (c.muted === 'always' || (c.muted === 'zero' && Number(v) === 0)) result.push('muted')
  if (signed(c)) result.push(tone(v))
  return result
}

// Строка «На уровне счёта»: подпись в колонке «Бумага», числа в колонках filled. Подпись занимает
// и пустые колонки до первого числа, пустые колонки между числами и после них сливаются в одну ячейку.
// Скрытая колонка не показывается, её число тоже.
type Span = {key: ColumnKey; colspan: number; empty: boolean}
function spans(filled: ColumnKey[]): Span[] {
  const result: Span[] = []
  for (const c of shown.value) {
    const last = result[result.length - 1]
    const has = c.key === 'ticker' || filled.includes(c.key)
    if (!has && last && (last.key === 'ticker' || last.empty)) {
      last.colspan++
      continue
    }
    result.push({key: c.key, colspan: 1, empty: !has})
  }
  return result
}

const unexplainedHelp =
  'Брокер иногда не отдаёт через API некоторые операции. Разница в деньгах на счёте вычитается.'

// «1 бумага», «3 бумаги», «73 бумаги», «11 бумаг».
function papers(n: number): string {
  const tens = n % 100, ones = n % 10
  if (tens >= 11 && tens <= 14) return `${n} бумаг`
  if (ones === 1) return `${n} бумага`
  if (ones >= 2 && ones <= 4) return `${n} бумаги`
  return `${n} бумаг`
}

const quantity = new Intl.NumberFormat('ru-RU', {maximumFractionDigits: 6})
function count(s: string): string {
  return s === '' ? '—' : quantity.format(Number(s))
}
// Кружок перед именем — SecurityAvatar; у денег вместо логотипа и буквы — символ валюты.
function avatarText(p: Position): string | undefined {
  if (p.kind !== 'currency') return undefined
  const sign = currencySign(p.ticker)
  return sign.length <= 2 ? sign : p.ticker.slice(0, 1)
}

// Доля: число и полоска; полная полоска — 25% и больше.
function shareWidth(s: string): string {
  return `${Math.min(Number(s) / 25, 1) * 100}%`
}
</script>

<template>
  <section class="positions" aria-label="Бумаги">
    <div class="head">
      <h2 class="label">Бумаги · {{ visible.length }}</h2>
      <label class="check"><input type="checkbox" v-model="showClosed" /> Закрытые позиции</label>
      <label class="check"><input type="checkbox" v-model="noGroups" /> Без групп</label>
      <div ref="picker" class="picker" @keydown.esc="picking = false">
        <button type="button" class="picker-toggle" aria-haspopup="true" :aria-expanded="picking" @click="picking = !picking">
          Колонки
          <svg width="10" height="10" viewBox="0 0 12 12" aria-hidden="true">
            <path d="M2.5 4.5l3.5 3.5 3.5-3.5" fill="none" stroke="var(--fg)" stroke-width="1.6" />
          </svg>
        </button>
        <div v-if="picking" class="popup">
          <label v-for="c in optional" :key="c.key" class="item">
            <input type="checkbox" :value="c.key" v-model="enabled" />
            <span>{{ c.title }}</span>
          </label>
        </div>
      </div>
    </div>

    <p v-if="error" class="message error">{{ error }}</p>
    <p v-else-if="!table" class="message muted">Загружаю…</p>

    <div v-else class="scroll" :class="{stale: loading}">
      <table>
        <thead>
          <tr>
            <th v-for="c in shown" :key="c.key" :class="{num: c.key !== 'ticker'}" :style="c.key === 'ticker' ? undefined : {width: numberWidth}" :aria-sort="ariaSort(c.key)">
              <button type="button" class="sort" :class="{active: sortKey === c.key}" v-tip="c.tip" @click="sortBy(c.key)">
                {{ c.title }}<span class="arrow">{{ sortIcon(c.key) }}</span>
              </button>
            </th>
          </tr>
        </thead>

        <tbody v-for="g in grouped" :key="g.kind">
          <tr v-if="!noGroups" class="group">
            <template v-for="c in shown" :key="c.key">
              <th v-if="c.key === 'ticker'" scope="rowgroup">
                <button type="button" class="toggle" :aria-expanded="open[g.kind]" @click="open[g.kind] = !open[g.kind]">
                  {{ open[g.kind] ? '▾' : '▸' }} {{ g.title }} <span class="muted">· {{ g.rows.length }}</span>
                </button>
              </th>
              <td v-else-if="c.total" class="num" :class="totalClass(c, g.totals)">{{ totalText(c, g.totals) }}</td>
              <td v-else></td>
            </template>
          </tr>
          <template v-if="noGroups || open[g.kind]">
            <tr
              v-for="p in g.rows"
              :key="p.key"
              :class="{closed: p.closed, card: hasCard(p), selected: p.key === selected}"
              :tabindex="hasCard(p) ? 0 : undefined"
              @click="openCard(p)"
              @keydown.enter="hasCard(p) && emit('select', p.key)"
            >
              <template v-for="c in shown" :key="c.key">
                <td v-if="c.key === 'ticker'" class="security">
                  <span class="security-box" v-tip.overflow="p.name || p.ticker">
                    <SecurityAvatar
                      class="avatar"
                      :logo="p.kind === 'currency' ? '' : p.logo"
                      :name="p.name"
                      :ticker="p.ticker"
                      :color="p.kind === 'currency' ? '' : p.color"
                      :text="avatarText(p)"
                    />
                    <span class="name">{{ p.name || p.ticker }}</span>
                    <span v-if="p.name && p.ticker" class="ticker">{{ p.ticker }}</span>
                  </span>
                </td>
                <td v-else-if="c.format === 'share'" class="num">
                  <span class="share">
                    <span>{{ p.share ? `${rub(p.share)}%` : '—' }}</span>
                    <span class="share-bar" aria-hidden="true"><span :style="{width: shareWidth(p.share)}"></span></span>
                  </span>
                </td>
                <td v-else class="num" :class="cellClass(c, p)">{{ cellText(c, p) }}</td>
              </template>
            </tr>
          </template>
        </tbody>

        <tbody>
          <tr class="group">
            <th scope="rowgroup" :colspan="shown.length">На уровне счёта</th>
          </tr>
          <tr class="dashed">
            <template v-for="s in spans(['profit'])" :key="s.key">
              <td v-if="s.key === 'ticker'" :colspan="s.colspan">Комиссии и налоги без бумаги</td>
              <td v-else-if="s.empty" :colspan="s.colspan"></td>
              <td v-else class="num muted">{{ signedRub(table.accountLevel) }}</td>
            </template>
          </tr>
          <tr v-if="table.overnight" class="dashed">
            <template v-for="s in spans(['profit'])" :key="s.key">
              <td v-if="s.key === 'ticker'" :colspan="s.colspan">Овернайт</td>
              <td v-else-if="s.empty" :colspan="s.colspan"></td>
              <td v-else class="num muted">{{ signedRub(table.overnight) }}</td>
            </template>
          </tr>
          <tr v-if="table.other" class="dashed">
            <template v-for="s in spans(['profit'])" :key="s.key">
              <td v-if="s.key === 'ticker'" :colspan="s.colspan">Прочие операции по счёту</td>
              <td v-else-if="s.empty" :colspan="s.colspan"></td>
              <td v-else class="num muted">{{ signedRub(table.other) }}</td>
            </template>
          </tr>
          <!-- Закрытые позиции скрыты, но их прибыль уже в итогах групп и таблицы: говорим, сколько. -->
          <tr v-if="!showClosed && hiddenClosed > 0" class="dashed">
            <template v-for="s in spans(['profit'])" :key="s.key">
              <td v-if="s.key === 'ticker'" :colspan="s.colspan">Закрытые позиции <span class="muted">· {{ papers(hiddenClosed) }}, скрыты</span></td>
              <td v-else-if="s.empty" :colspan="s.colspan"></td>
              <td v-else class="num muted">{{ signedRub(table.closedProfit || '0') }}</td>
            </template>
          </tr>
          <tr class="dashed">
            <template v-for="s in spans(['value', 'profit'])" :key="s.key">
              <td v-if="s.key === 'ticker'" :colspan="s.colspan">
                Необъяснённое расхождение <HelpMark :text="unexplainedHelp" />
                <span v-if="Number(table.unexplained) === 0" class="badge">Сходится</span>
              </td>
              <td v-else-if="s.empty" :colspan="s.colspan"></td>
              <td v-else-if="s.key === 'value'" class="num muted">{{ signedRub(table.unexplained) }}</td>
              <td v-else class="num muted">{{ table.unexplainedProfit ? signedRub(table.unexplainedProfit) : '—' }}</td>
            </template>
          </tr>
        </tbody>

        <tfoot>
          <tr>
            <template v-for="c in shown" :key="c.key">
              <th v-if="c.key === 'ticker'" scope="row">Итого</th>
              <td v-else-if="c.total" class="num" :class="totalClass(c, tableTotals)">{{ totalText(c, tableTotals) }}</td>
              <td v-else></td>
            </template>
          </tr>
        </tfoot>
      </table>
    </div>

  </section>
</template>

<style scoped>
.positions {
  border: 1px solid var(--line);
  background: var(--panel);
}
.head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 20px;
  padding: 10px 18px;
  border-bottom: 1px solid var(--line);
}
.head h2 {
  margin: 0 auto 0 0;
}
.check {
  display: flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
}
.check input {
  width: 16px;
  height: 16px;
  margin: 0;
  accent-color: var(--fg);
}
.picker {
  position: relative;
}
.picker-toggle {
  height: 30px;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 0 10px;
  border: 1px solid var(--line);
  background: transparent;
  cursor: pointer;
}
.popup {
  position: absolute;
  top: 34px;
  right: 0;
  z-index: 40;
  min-width: 220px;
  padding: 6px 0;
  background: var(--panel);
  border: 1px solid var(--fg);
  box-shadow: 0 16px 40px rgba(0, 0, 0, .35);
}
.item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 7px 12px;
  white-space: nowrap;
  cursor: pointer;
}
.item input {
  width: 15px;
  height: 15px;
  margin: 0;
  accent-color: var(--fg);
}
.message {
  margin: 0;
  padding: 12px;
}
.error {
  color: var(--neg);
}
.scroll {
  overflow-x: auto;
}
/* Ячейки не переносятся (nowrap): когда колонок много и окно узкое, таблица шире окна и прокручивается
   в .scroll. Ширины колонок — numberWidth и .security-box. */
table {
  width: 100%;
  border-collapse: collapse;
}
th, td {
  padding: 10px 14px;
  text-align: left;
  font-weight: inherit;
  white-space: nowrap;
}
td.num, th.num {
  text-align: right;
}
td {
  font-family: var(--cond);
  font-size: 15px;
  border-bottom: 1px solid var(--dim);
}
thead th {
  padding-top: 0;
  padding-bottom: 0;
  border-bottom: 1px solid var(--line);
}
.sort {
  width: 100%;
  height: 40px;
  padding: 0;
  border: 0;
  background: transparent;
  text-align: inherit;
  color: var(--muted);
  font-family: var(--cond);
  font-size: 12px;
  font-weight: 600;
  letter-spacing: .06em;
  text-transform: uppercase;
  cursor: pointer;
}
.sort.active {
  color: var(--fg);
}
.arrow {
  margin-left: 4px;
}
.group > * {
  padding: 10px 14px;
  background: var(--sub);
  border-bottom: 1px solid var(--line);
  font-family: var(--cond);
  font-size: 15px;
  font-weight: 600;
}
.toggle {
  padding: 0;
  border: 0;
  background: transparent;
  font-weight: 600;
  cursor: pointer;
}
/* max-width у ячеек таблицы не работает, поэтому обрезает обёртка; полное название — в v-tip.overflow. */
.security-box {
  display: block;
  max-width: 360px;
  overflow: hidden;
  text-overflow: ellipsis;
}
.avatar {
  margin-right: 10px;
}
.name {
  font-family: var(--sans);
  font-size: 15px;
  font-weight: 600;
  vertical-align: middle;
}
.ticker {
  margin-left: 8px;
  font-size: 12px;
  color: var(--muted);
  vertical-align: middle;
}
.strong {
  font-weight: 600;
}
.closed {
  opacity: 0.6;
}
.card {
  cursor: pointer;
}
.card:hover td {
  background: var(--sub);
}
.selected td, .selected:hover td {
  background: var(--dim);
}
.selected td:first-child {
  box-shadow: inset 3px 0 0 var(--me);
}
.share {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}
.share-bar {
  display: inline-block;
  width: 60px;
  height: 4px;
  background: var(--dim);
}
.share-bar > span {
  display: block;
  height: 100%;
  background: var(--fg);
}
.dashed td {
  border-bottom-style: dashed;
  font-family: var(--sans);
  font-size: 13px;
}
.dashed td.num {
  font-family: var(--cond);
  font-size: 15px;
}
.badge {
  margin-left: 8px;
  padding: 1px 6px;
  border: 1px solid var(--pos);
  color: var(--pos);
  font-family: var(--cond);
  font-size: 11px;
  font-weight: 600;
  letter-spacing: .06em;
  text-transform: uppercase;
}
tfoot th, tfoot td {
  padding: 12px 14px;
  border-bottom: 0;
  font-family: var(--cond);
  font-size: 16px;
  font-weight: 700;
}
</style>
