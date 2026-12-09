<script setup lang="ts">
import {computed, ref} from 'vue'
import type {Found, ProportionRow, Proportions} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import HelpMark from '../HelpMark.vue'
import SecurityAvatar from '../SecurityAvatar.vue'
import SecurityPicker from './SecurityPicker.vue'
import {currencyHint, currencySign} from '../../currency'
import {percentTotal, showPercent, validPercent} from '../../percent'
import {day, rub, signedRub} from '../../format'
import {rowID, type TargetRow} from './targetRow'
import {vTip} from '../../tip'

// Цели и план одной таблицей. Строки целей живут на странице: таблица сообщает о каждом изменении
// (change), а цифры плана берёт из ответа Go по uid строки. План считает Go, окно только показывает.
// «Сейчас» и «После» — доли от всего счёта; «Цель» — как задано в целях.
// stale — цели или деньги уже поменялись, а план ещё прежний: его цифры видны бледнее.
// failed — пересчитать после сохранения целей не удалось: текст вместо «Пересчитываю…».
const plansHelp =
  'Добавьте бумаги и задайте, какую долю счёта должна занимать каждая, всего 100 %. ' +
  'Fireball посчитает, сколько лотов купить на свободные деньги или на вашу сумму, чтобы приблизиться к этим долям. ' +
  'С галочкой «Разрешить продажи» план предложит и продать часть бумаг, доля которых выше цели. ' +
  'Заявки Fireball не выставляет, сделки вы совершаете сами в приложении брокера.'

const props = defineProps<{
  accountID: string
  rows: TargetRow[]
  plan: Proportions | null
  error: string
  waiting: string
  stale: boolean
  failed: string
}>()
const emit = defineEmits<{change: [rows: TargetRow[]]}>()

// Цифры плана по uid строки.
const planned = computed(() => new Map((props.plan?.rows ?? []).map(r => [r.uid, r])))
const isPlanned = computed(() => props.plan?.planned === true)

// Позиции вне целей — строки плана, которых нет среди целей (появляются при «Разрешить продажи»).
const outside = computed(() => (props.plan?.rows ?? []).filter(r => r.target === '0' && !props.rows.some(t => t.key === r.key)))

// Ввод: доля, смена бумаги, удаление, новая бумага.
function update(rows: TargetRow[]) {
  emit('change', rows)
}
function setWeight(id: number, weight: string) {
  update(props.rows.map(r => (r.id === id ? {...r, weight} : r)))
}
function remove(id: number) {
  update(props.rows.filter(r => r.id !== id))
}

// Строка, в которой сейчас ищут другую бумагу; adding — открыт поиск новой бумаги в последней строке.
const changing = ref<number | null>(null)
const adding = ref(false)

function fields(f: Found) {
  return {key: f.key, uid: f.uid, ticker: f.ticker, name: f.name, logo: f.logo, color: f.color, currency: f.currency}
}
function replace(id: number, f: Found) {
  changing.value = null
  update(props.rows.map(r => (r.id === id ? {...r, ...fields(f)} : r)))
}
function add(f: Found) {
  adding.value = false
  update([...props.rows, {id: rowID(), ...fields(f), weight: ''}])
}

// Ключи бумаг других строк: одна цель на бумагу.
function taken(id: number | null): string[] {
  return props.rows.filter(r => r.id !== id).map(r => r.key)
}

const total = computed(() => percentTotal(props.rows.map(r => r.weight)))

// Почему плана нет: доли не дают 100 % или у кого-то ещё нет цены.
const reason = computed(() => {
  if (props.error) return props.error
  if (props.waiting) return props.waiting
  const p = props.plan
  if (!p || p.planned) return ''
  if (props.rows.length === 0) return 'Добавьте бумаги в цели'
  if (total.value.sign !== 0) return 'Доли целей должны давать 100 %'
  const missing = (p.rows ?? []).filter(r => r.noPrice).map(r => r.ticker)
  return missing.length ? `Нет цены у ${missing.join(', ')}: загружаю` : ''
})

// Дата цен — одна под таблицей: та, что у большинства бумаг (при равенстве — более поздняя).
// В ячейке дата видна только у бумаг, у которых цена на другой день.
const priceDay = computed(() => {
  const counts = new Map<string, number>()
  for (const r of props.plan?.rows ?? []) if (r.priceDate) counts.set(r.priceDate, (counts.get(r.priceDate) ?? 0) + 1)
  let best = ''
  for (const [d, n] of counts) {
    const was = counts.get(best) ?? 0
    if (n > was || (n === was && d > best)) best = d
  }
  return best
})

function cell(p: ProportionRow | undefined, value: string | undefined, show: (s: string) => string): string {
  return p && isPlanned.value && value ? show(value) : '—'
}
function lots(p: ProportionRow | undefined): string {
  if (!p || !isPlanned.value) return '—'
  return p.lots > 0 ? `+${p.lots}` : p.lots < 0 ? `−${-p.lots}` : '0'
}
function tone(p: ProportionRow | undefined): string {
  if (!p || !isPlanned.value) return 'muted'
  return p.lots > 0 ? 'pos' : p.lots < 0 ? 'neg' : 'muted'
}
function percent(s: string): string {
  return `${rub(s)} %`
}
</script>

<template>
  <section class="table-block" aria-label="Цели и план">
    <div class="head">
      <h2 class="label">Цели и план · {{ rows.length }} <HelpMark :text="plansHelp" /></h2>
      <span v-if="stale" class="muted">Пересчитываю…</span>
      <span v-else-if="failed" class="error" role="alert">{{ failed }}</span>
    </div>

    <div class="scroll">
      <table>
        <thead>
          <tr>
            <th class="label">Бумага</th>
            <th class="label num" v-tip="'Доля от всего счёта сегодня'">Сейчас</th>
            <th class="label num" v-tip="'Доля, которую вы задали в целях'">Цель</th>
            <th class="label num">Лоты</th>
            <th class="label num">Сумма, ₽</th>
            <th class="label num" v-tip="'Доля от всего счёта после плана'">После</th>
            <th class="label num">Цена лота, ₽</th>
            <th class="remove-col"><span class="sr">Убрать</span></th>
          </tr>
        </thead>

        <tbody>
          <tr v-for="r in rows" :key="r.id" class="target">
            <td class="security">
              <SecurityPicker
                v-if="changing === r.id"
                :accountID="accountID"
                :taken="taken(r.id)"
                autofocus
                @pick="f => replace(r.id, f)"
                @cancel="changing = null"
              />
              <template v-else>
                <button type="button" class="paper" v-tip="'Сменить бумагу'" @click="changing = r.id">
                  <SecurityAvatar :logo="r.logo" :name="r.name" :ticker="r.ticker" :color="r.color" />
                  <span class="name">{{ r.name || r.ticker }}</span>
                  <span class="ticker">{{ r.ticker }}</span>
                  <span v-if="r.currency && r.currency !== 'RUB'" class="currency" v-tip="r.currency">{{ currencySign(r.currency) }}</span>
                </button>
                <span v-if="r.currency && r.currency !== 'RUB'" class="hint">{{ currencyHint(r.currency) }}</span>
              </template>
            </td>
            <td class="num muted" :class="{stale}">{{ planned.get(r.uid) ? percent(planned.get(r.uid)!.share) : '—' }}</td>
            <td class="num">
              <input
                type="text"
                inputmode="decimal"
                :class="['weight', {invalid: !validPercent(r.weight)}]"
                :value="r.weight"
                placeholder="0"
                aria-label="Цель, %"
                v-tip="validPercent(r.weight) ? undefined : 'Нужно число от 0 до 100'"
                @input="e => setWeight(r.id, (e.target as HTMLInputElement).value)"
              /><span class="unit">%</span>
            </td>
            <td class="num strong" :class="[tone(planned.get(r.uid)), {stale}]">{{ lots(planned.get(r.uid)) }}</td>
            <td class="num" :class="[tone(planned.get(r.uid)), {stale}]">{{ cell(planned.get(r.uid), planned.get(r.uid)?.amount, signedRub) }}</td>
            <td class="num" :class="{stale}">{{ cell(planned.get(r.uid), planned.get(r.uid)?.shareAfter, percent) }}</td>
            <td v-if="planned.get(r.uid)?.noPrice" class="num muted">загружаю цену</td>
            <td v-else class="num" :class="{stale}">
              {{ rub(planned.get(r.uid)?.lotPrice) }}
              <span v-if="planned.get(r.uid)?.priceDate && planned.get(r.uid)!.priceDate !== priceDay" class="date">от {{ day(planned.get(r.uid)!.priceDate) }}</span>
            </td>
            <td class="remove-col">
              <button type="button" class="remove" aria-label="Убрать бумагу" v-tip="'Убрать бумагу'" @click="remove(r.id)">✕</button>
            </td>
          </tr>

          <tr v-for="p in outside" :key="p.uid" class="outside">
            <td class="security">
              <span class="paper static">
                <SecurityAvatar :logo="p.logo" :name="p.name" :ticker="p.ticker" :color="p.color" />
                <span class="name">{{ p.name || p.ticker }}</span>
                <span class="ticker">{{ p.ticker }}</span>
                <span v-if="p.currency && p.currency !== 'RUB'" class="currency" v-tip="p.currency">{{ currencySign(p.currency) }}</span>
              </span>
            </td>
            <td class="num muted" :class="{stale}">{{ percent(p.share) }}</td>
            <td class="num muted">0 %</td>
            <td class="num strong" :class="[tone(p), {stale}]">{{ lots(p) }}</td>
            <td class="num" :class="[tone(p), {stale}]">{{ cell(p, p.amount, signedRub) }}</td>
            <td class="num" :class="{stale}">{{ cell(p, p.shareAfter, percent) }}</td>
            <td class="num" :class="{stale}">
              {{ rub(p.lotPrice) }}
              <span v-if="p.priceDate && p.priceDate !== priceDay" class="date">от {{ day(p.priceDate) }}</span>
            </td>
            <td class="remove-col"></td>
          </tr>

          <tr class="add-row">
            <td colspan="8">
              <SecurityPicker
                v-if="adding"
                :accountID="accountID"
                :taken="taken(null)"
                autofocus
                @pick="add"
                @cancel="adding = false"
              />
              <button v-else type="button" class="add" @click="adding = true">+ Добавить бумагу</button>
            </td>
          </tr>
        </tbody>

        <tfoot>
          <tr>
            <th scope="row">Итого</th>
            <td></td>
            <td class="num total">
              <span v-if="total.sign === 0">{{ total.total }} % <span class="pos" aria-label="ровно 100 %">✓</span></span>
              <span v-else-if="total.sign > 0" class="muted">распределите ещё {{ total.rest }} %</span>
              <span v-else class="neg">лишние {{ total.rest }} %</span>
            </td>
            <td colspan="5" class="reason" :class="{error: !!error}">{{ reason }}</td>
          </tr>
        </tfoot>
      </table>
    </div>

    <div v-if="isPlanned && plan" class="totals" :class="{stale}">
      <span><span class="label">Вложено</span> <span class="sum">{{ rub(plan.invested) }} ₽</span></span>
      <span><span class="label">Остаток</span> <span class="sum">{{ rub(plan.leftover) }} ₽</span></span>
    </div>
    <p v-if="priceDay" class="message muted">Цены от {{ day(priceDay) }}</p>
    <p v-if="plan?.excluded?.length" class="message muted">Не участвуют: {{ plan.excluded.join(', ') }}</p>
  </section>
</template>

<style scoped>
.table-block {
  border: 1px solid var(--line);
  background: var(--panel);
}
.head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 10px 18px;
  border-bottom: 1px solid var(--line);
}
.head h2 {
  margin: 0;
}
.head .error {
  color: var(--neg);
}
.scroll {
  overflow-x: auto;
}
table {
  width: 100%;
  min-width: 940px;
  border-collapse: collapse;
}
th, td {
  padding: 8px 14px;
  text-align: left;
  font-weight: inherit;
  white-space: nowrap;
}
thead th {
  height: 40px;
  padding-top: 0;
  padding-bottom: 0;
  border-bottom: 1px solid var(--line);
}
.num {
  text-align: right;
}
td {
  font-family: var(--cond);
  font-size: 15px;
  border-bottom: 1px solid var(--dim);
}
.stale {
  opacity: 0.5;
}
.security {
  width: 40%;
  max-width: 380px;
  white-space: normal;
}
.paper {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
  max-width: 100%;
  height: 36px;
  padding: 0 8px;
  margin-left: -9px;
  border: 1px solid transparent;
  background: transparent;
  text-align: left;
  cursor: pointer;
}
.paper:hover {
  border-color: var(--line);
}
.paper.static {
  cursor: default;
}
.paper.static:hover {
  border-color: transparent;
}
.name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-family: var(--sans);
  font-size: 15px;
  font-weight: 600;
}
.ticker {
  font-size: 12px;
  color: var(--muted);
  white-space: nowrap;
}
.currency {
  min-width: 22px;
  padding: 0 4px;
  border: 1px solid var(--line);
  font-size: 12px;
  text-align: center;
}
.hint {
  display: block;
  margin: 2px 0 0 34px;
  font-family: var(--sans);
  font-size: 12px;
}
.weight {
  width: 72px;
  height: 32px;
  padding: 0 8px;
  border: 1px solid var(--line);
  border-radius: 0;
  background: transparent;
  color: var(--fg);
  font-family: var(--cond);
  font-size: 15px;
  text-align: right;
  outline: none;
}
.weight:focus {
  border-color: var(--fg);
}
.weight.invalid {
  border-color: var(--neg);
}
.unit {
  margin-left: 4px;
  color: var(--muted);
}
.strong {
  font-weight: 600;
}
.date {
  margin-left: 6px;
  font-size: 12px;
  color: var(--muted);
}
/* Позиции вне целей — справочно: их продаёт план, цель у них не задаётся. */
.outside > td {
  opacity: 0.7;
}
.outside > td.stale {
  opacity: 0.4;
}
/* ✕ — только у строки под мышью или с фокусом, чтобы не рябило. */
.remove-col {
  width: 44px;
  padding-left: 0;
  padding-right: 8px;
}
.remove {
  width: 32px;
  height: 32px;
  border: 1px solid var(--line);
  background: transparent;
  color: var(--muted);
  cursor: pointer;
  opacity: 0;
}
.target:hover .remove, .remove:focus-visible {
  opacity: 1;
}
.remove:hover {
  color: var(--fg);
}
.add-row td {
  border-bottom: 1px solid var(--line);
}
.add {
  height: 32px;
  padding: 0 12px;
  border: 1px solid var(--line);
  background: transparent;
  cursor: pointer;
}
tfoot th, tfoot td {
  padding: 12px 14px;
  border-bottom: 0;
  font-family: var(--cond);
  font-size: 16px;
  font-weight: 700;
}
tfoot .reason {
  font-family: var(--sans);
  font-size: 13px;
  font-weight: 400;
  color: var(--muted);
  white-space: normal;
}
tfoot .reason.error {
  color: var(--neg);
}
.sr {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip: rect(0 0 0 0);
}
.totals {
  display: flex;
  gap: 32px;
  padding: 12px 18px;
  border-top: 1px solid var(--line);
}
.sum {
  margin-left: 6px;
  font-family: var(--cond);
  font-size: 16px;
  font-weight: 700;
}
.message {
  margin: 0;
  padding: 0 18px 10px;
  font-size: 12px;
}
.totals + .message, .message:first-of-type {
  padding-top: 10px;
}
</style>
