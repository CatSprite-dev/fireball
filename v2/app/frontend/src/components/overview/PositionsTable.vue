<script setup lang="ts">
import {computed, reactive, ref, watch} from 'vue'
import {PortfolioService} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import type {Position, PositionTable} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import HelpMark from '../HelpMark.vue'
import {rub, signedRub, tone} from '../../format'
import {dataVersion, errorText} from '../../data'

const props = defineProps<{accountIDs: string[] | null; period: string}>()

type ColumnKey = 'ticker' | 'quantity' | 'value' | 'invested' | 'paper' | 'realized' | 'income' | 'profit' | 'share'
type Column = {key: ColumnKey; title: string; tip: string}

const columns: Column[] = [
  {key: 'ticker', title: 'Бумага', tip: 'Тикер и название'},
  {key: 'quantity', title: 'Кол-во', tip: 'Количество на сегодня'},
  {key: 'value', title: 'Стоимость, ₽', tip: 'Рыночная стоимость сегодня'},
  {key: 'invested', title: 'Вложено, ₽', tip: 'Стоимость остатка по средней цене'},
  {key: 'paper', title: 'Бумажная, ₽', tip: 'Бумажная — изменение за период по тому, что держите сейчас'},
  {key: 'realized', title: 'Зафиксировано, ₽', tip: 'Зафиксировано — продажи, погашения, комиссии и вариационная маржа: то, что уже не зависит от цены'},
  {key: 'income', title: 'Выплаты, ₽', tip: 'Дивиденды и купоны за период за вычетом налогов на них'},
  {key: 'profit', title: 'Прибыль, ₽', tip: 'Бумажная + зафиксировано + выплаты за период'},
  {key: 'share', title: 'Доля', tip: 'Доля в стоимости выбранных счетов'},
]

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

// Ответы могут прийти не по порядку, если выбор меняют быстро: показываем только последний запрос.
let request = 0

watch([() => props.accountIDs, () => props.period, dataVersion], async ([ids, period], old) => {
  if (ids === null || dataVersion.value === 0) return
  const current = ++request
  // Пока Go обновляет данные, таблица показывает старые строки: сброс — только при смене счетов или периода.
  if (!old || ids !== old[0] || period !== old[1]) table.value = null
  error.value = ''
  try {
    const result = await PortfolioService.Positions(ids, period)
    if (current === request) table.value = result
  } catch (e) {
    if (current === request) error.value = errorText(e)
  }
}, {immediate: true})

// Сортировка: повторный клик по той же колонке меняет направление. Сортируется внутри групп.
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
function sortIcon(key: ColumnKey) {
  if (sortKey.value !== key) return ''
  return sortDesc.value ? '↓' : '↑'
}
function ariaSort(key: ColumnKey) {
  if (sortKey.value !== key) return 'none'
  return sortDesc.value ? 'descending' : 'ascending'
}

// Деньги приходят строкой; в число — только для показа и сортировки.
function compare(a: Position, b: Position): number {
  const key = sortKey.value
  const result = key === 'ticker'
    ? (a.name || a.ticker).localeCompare(b.name || b.ticker, 'ru')
    : (a[key] === '' ? -Infinity : Number(a[key])) - (b[key] === '' ? -Infinity : Number(b[key]))
  return sortDesc.value ? -result : result
}

const visible = computed(() =>
  (table.value?.positions ?? []).filter(p => showClosed.value || !p.closed).sort(compare),
)

// Итоги групп и всей таблицы считает Go: окно деньги не складывает.
// Итог группы — по всем её позициям, вместе с закрытыми, даже когда они скрыты.
const grouped = computed(() => {
  if (noGroups.value) return [{kind: 'all', title: '', rows: visible.value, value: '', paper: '', realized: '', income: '', profit: ''}]
  return groups
    .map(g => {
      const total = table.value?.groups?.find(t => t.kind === g.kind)
      const rows = visible.value.filter(p => p.kind === g.kind)
      return {
        ...g,
        rows,
        value: total?.value ?? '',
        paper: total?.paper ?? '',
        realized: total?.realized ?? '',
        income: total?.income ?? '',
        profit: total?.profit ?? '',
      }
    })
    .filter(g => g.rows.length > 0)
})

const unexplainedHelp =
  'Брокер не отдаёт через API некоторые операции (например, налог при закрытии ИИС). ' +
  'Разница в деньгах на счёте вычитается, чтобы цифры сходились с брокером'

const quantity = new Intl.NumberFormat('ru-RU', {maximumFractionDigits: 6})
function count(s: string): string {
  return s === '' ? '—' : quantity.format(Number(s))
}
// Кружок перед именем: логотип брокера; нет его — первая буква имени на фирменном цвете
// (нет цвета — на сером); у денег — символ валюты.
const currencySigns: Record<string, string> = {RUB: '₽', USD: '$', EUR: '€', CNY: '¥', JPY: '¥'}
const broken = reactive<Record<string, boolean>>({})
function showLogo(p: Position): boolean {
  return p.kind !== 'currency' && p.logo !== '' && !broken[p.logo]
}
function avatarText(p: Position): string {
  if (p.kind === 'currency') return currencySigns[p.ticker] ?? p.ticker.slice(0, 1)
  return (p.name || p.ticker).slice(0, 1).toUpperCase()
}
function avatarStyle(p: Position): Record<string, string> {
  if (showLogo(p)) return {}
  const background = p.kind !== 'currency' && /^#[0-9a-f]{6}$/i.test(p.color) ? p.color : ''
  return background ? {background, color: lightColor(background) ? '#0d0e10' : '#ffffff'} : {}
}
// Светлый ли цвет "#rrggbb": тогда буква на нём тёмная.
function lightColor(hex: string): boolean {
  const [r, g, b] = [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16))
  return 0.299 * r + 0.587 * g + 0.114 * b > 160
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
    </div>

    <p v-if="error" class="message error">{{ error }}</p>
    <p v-else-if="!table" class="message muted">Загружаю…</p>

    <div v-else class="scroll">
      <table>
        <thead>
          <tr>
            <th v-for="c in columns" :key="c.key" :class="{num: c.key !== 'ticker'}" :aria-sort="ariaSort(c.key)">
              <button type="button" class="sort" :class="{active: sortKey === c.key}" :title="c.tip" @click="sortBy(c.key)">
                {{ c.title }}<span class="arrow">{{ sortIcon(c.key) }}</span>
              </button>
            </th>
          </tr>
        </thead>

        <tbody v-for="g in grouped" :key="g.kind">
          <tr v-if="!noGroups" class="group">
            <th scope="rowgroup">
              <button type="button" class="toggle" :aria-expanded="open[g.kind]" @click="open[g.kind] = !open[g.kind]">
                {{ open[g.kind] ? '▾' : '▸' }} {{ g.title }} <span class="muted">· {{ g.rows.length }}</span>
              </button>
            </th>
            <td></td>
            <td class="num">{{ rub(g.value) }}</td>
            <td></td>
            <td class="num" :class="tone(g.paper)">{{ signedRub(g.paper) }}</td>
            <td class="num" :class="tone(g.realized)">{{ signedRub(g.realized) }}</td>
            <td class="num">{{ rub(g.income) }}</td>
            <td class="num" :class="tone(g.profit)">{{ signedRub(g.profit) }}</td>
            <td></td>
          </tr>
          <template v-if="noGroups || open[g.kind]">
            <tr v-for="p in g.rows" :key="p.key" :class="{closed: p.closed}">
              <td class="security">
                <span class="avatar" :style="avatarStyle(p)" aria-hidden="true">
                  <img v-if="showLogo(p)" :src="p.logo" alt="" @error="broken[p.logo] = true" />
                  <template v-else>{{ avatarText(p) }}</template>
                </span>
                <span class="name">{{ p.name || p.ticker }}</span>
                <span v-if="p.name" class="ticker">{{ p.ticker }}</span>
              </td>
              <td class="num muted">{{ count(p.quantity) }}</td>
              <td class="num strong">{{ rub(p.value) }}</td>
              <td class="num muted">{{ rub(p.invested) }}</td>
              <td class="num" :class="tone(p.paper)">{{ signedRub(p.paper) }}</td>
              <td class="num" :class="tone(p.realized)">{{ signedRub(p.realized) }}</td>
              <td class="num" :class="{muted: Number(p.income) === 0}">{{ rub(p.income) }}</td>
              <td class="num strong" :class="tone(p.profit)">{{ signedRub(p.profit) }}</td>
              <td class="num">
                <span class="share">
                  <span>{{ p.share ? `${rub(p.share)}%` : '—' }}</span>
                  <span class="share-bar" aria-hidden="true"><span :style="{width: shareWidth(p.share)}"></span></span>
                </span>
              </td>
            </tr>
          </template>
        </tbody>

        <tbody>
          <tr class="group">
            <th scope="rowgroup" :colspan="columns.length">На уровне счёта</th>
          </tr>
          <tr class="dashed">
            <td colspan="7">Комиссии и налоги без бумаги</td>
            <td class="num muted">{{ signedRub(table.accountLevel) }}</td>
            <td></td>
          </tr>
          <tr class="dashed">
            <td colspan="2">
              Необъяснённое расхождение <HelpMark :text="unexplainedHelp" />
              <span v-if="Number(table.unexplained) === 0" class="badge">Сходится</span>
            </td>
            <td class="num muted">{{ signedRub(table.unexplained) }}</td>
            <td colspan="4"></td>
            <td class="num muted">{{ table.unexplainedProfit ? signedRub(table.unexplainedProfit) : '—' }}</td>
            <td></td>
          </tr>
        </tbody>

        <tfoot>
          <tr>
            <th scope="row">Итого</th>
            <td></td>
            <td class="num">{{ rub(table.totalValue) }}</td>
            <td></td>
            <td class="num" :class="tone(table.totalPaper)">{{ signedRub(table.totalPaper) }}</td>
            <td class="num" :class="tone(table.totalRealized)">{{ signedRub(table.totalRealized) }}</td>
            <td class="num">{{ rub(table.totalIncome) }}</td>
            <td class="num" :class="tone(table.totalProfit)">{{ signedRub(table.totalProfit) }}</td>
            <td></td>
          </tr>
          <!-- Закрытые позиции скрыты, но их прибыль уже в итогах групп и таблицы: говорим, сколько. -->
          <tr v-if="!showClosed && table.closedProfit" class="footnote">
            <td :colspan="columns.length">В итог входит {{ signedRub(table.closedProfit) }} ₽ по закрытым позициям. Включите «Закрытые позиции», чтобы увидеть их.</td>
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
table {
  width: 100%;
  min-width: 1000px;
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
.security {
  max-width: 320px;
  overflow: hidden;
  text-overflow: ellipsis;
}
.avatar {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  margin-right: 10px;
  border-radius: 50%;
  overflow: hidden;
  vertical-align: middle;
  background: #3a3f47;
  color: var(--fg);
  font-family: var(--sans);
  font-size: 12px;
  font-weight: 600;
}
.avatar img {
  width: 100%;
  height: 100%;
  object-fit: cover;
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
/* Строка про закрытые позиции — сразу под «Итого», мелко. */
tfoot .footnote td {
  padding-top: 0;
  font-family: var(--sans);
  font-size: 13px;
  font-weight: 400;
  color: var(--muted);
  white-space: normal;
}
</style>
