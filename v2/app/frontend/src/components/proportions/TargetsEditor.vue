<script setup lang="ts">
import {computed, ref} from 'vue'
import type {Found} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import SecurityAvatar from '../SecurityAvatar.vue'
import SecurityPicker from './SecurityPicker.vue'
import {currencySign} from '../../currency'
import {percentTotal, validPercent} from '../../percent'
import {rowID, type TargetRow} from './targetRow'

// Список целей. Строки живут на странице: редактор только сообщает о каждом изменении (change).
const props = defineProps<{accountID: string; rows: TargetRow[]}>()
const emit = defineEmits<{change: [rows: TargetRow[]]}>()

// Строки, в которых сейчас ищут бумагу: новая строка без бумаги или «сменить бумагу».
const searching = ref<Set<number>>(new Set())

function update(rows: TargetRow[]) {
  emit('change', rows)
}

function add() {
  const row: TargetRow = {id: rowID(), key: '', uid: '', ticker: '', name: '', logo: '', color: '', currency: '', weight: ''}
  searching.value = new Set(searching.value).add(row.id)
  update([...props.rows, row])
}

function remove(id: number) {
  update(props.rows.filter(r => r.id !== id))
}

function setWeight(id: number, weight: string) {
  update(props.rows.map(r => (r.id === id ? {...r, weight} : r)))
}

function pick(id: number, f: Found) {
  stopSearch(id)
  update(props.rows.map(r => (r.id === id
    ? {...r, key: f.key, uid: f.uid, ticker: f.ticker, name: f.name, logo: f.logo, color: f.color, currency: f.currency}
    : r)))
}

function startSearch(id: number) {
  searching.value = new Set(searching.value).add(id)
}

// Отмена поиска: у строки без бумаги отменять нечего — она так и остаётся с полем поиска.
function stopSearch(id: number) {
  const next = new Set(searching.value)
  next.delete(id)
  searching.value = next
}

// Ключи бумаг других строк: одна цель на бумагу.
function taken(id: number): string[] {
  return props.rows.filter(r => r.id !== id && r.key !== '').map(r => r.key)
}

const total = computed(() => percentTotal(props.rows.map(r => r.weight)))
</script>

<template>
  <section class="targets" aria-label="Цели">
    <div class="head">
      <h2 class="label">Цели · {{ rows.length }}</h2>
      <span class="label">Доля, %</span>
    </div>

    <p v-if="rows.length === 0" class="message muted">Добавьте бумаги и укажите, какую долю счёта они должны занимать.</p>

    <div v-for="r in rows" :key="r.id" class="row">
      <SecurityPicker
        v-if="r.uid === '' || searching.has(r.id)"
        :accountID="accountID"
        :taken="taken(r.id)"
        autofocus
        @pick="f => pick(r.id, f)"
        @cancel="r.uid !== '' && stopSearch(r.id)"
      />
      <button v-else type="button" class="security" title="Сменить бумагу" @click="startSearch(r.id)">
        <SecurityAvatar :logo="r.logo" :name="r.name" :ticker="r.ticker" :color="r.color" />
        <span class="name">{{ r.name || r.ticker }}</span>
        <span class="ticker">{{ r.ticker }}</span>
        <span class="currency" :title="r.currency">{{ currencySign(r.currency) }}</span>
      </button>

      <input
        type="text"
        inputmode="decimal"
        :class="['weight', {invalid: !validPercent(r.weight)}]"
        :value="r.weight"
        placeholder="0"
        aria-label="Доля, %"
        :title="validPercent(r.weight) ? undefined : 'Нужно число от 0 до 100'"
        @input="e => setWeight(r.id, (e.target as HTMLInputElement).value)"
      />
      <button type="button" class="remove" aria-label="Убрать бумагу" title="Убрать бумагу" @click="remove(r.id)">✕</button>
    </div>

    <div class="foot">
      <button type="button" class="add" @click="add">+ Добавить бумагу</button>
      <span class="total">
        Итого {{ total.total }} %
        <span v-if="total.sign === 0" class="pos" aria-label="ровно 100 %">✓</span>
        <span v-else-if="total.sign > 0" class="muted">· распределите ещё {{ total.rest }} %</span>
        <span v-else class="neg">· лишние {{ total.rest }} %</span>
      </span>
    </div>
  </section>
</template>

<style scoped>
.targets {
  border: 1px solid var(--line);
  background: var(--panel);
}
.head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 10px 18px;
  padding-right: 70px;
  border-bottom: 1px solid var(--line);
}
.head h2 {
  margin: 0;
}
.message {
  margin: 0;
  padding: 12px 18px;
}
.row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 90px 36px;
  gap: 8px;
  align-items: start;
  padding: 8px 18px;
  border-bottom: 1px solid var(--dim);
}
.security {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
  height: 36px;
  padding: 0 10px;
  border: 1px solid transparent;
  background: transparent;
  text-align: left;
  cursor: pointer;
}
.security:hover {
  border-color: var(--line);
}
.name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 15px;
  font-weight: 600;
}
.ticker {
  font-family: var(--cond);
  font-size: 12px;
  color: var(--muted);
  white-space: nowrap;
}
.currency {
  min-width: 22px;
  padding: 0 4px;
  border: 1px solid var(--line);
  font-family: var(--cond);
  font-size: 12px;
  text-align: center;
}
.weight {
  width: 100%;
  height: 36px;
  padding: 0 10px;
  border: 1px solid var(--line);
  border-radius: 0;
  background: transparent;
  color: var(--fg);
  font-family: var(--cond);
  font-size: 15px;
  text-align: right;
  outline: none;
  -webkit-user-select: text;
  user-select: text;
}
.weight:focus {
  border-color: var(--fg);
}
.weight.invalid {
  border-color: var(--neg);
}
.remove {
  width: 36px;
  height: 36px;
  border: 1px solid var(--line);
  background: transparent;
  color: var(--muted);
  cursor: pointer;
}
.remove:hover {
  color: var(--fg);
}
.foot {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: center;
  gap: 8px 20px;
  padding: 10px 18px;
}
.add {
  height: 32px;
  padding: 0 12px;
  border: 1px solid var(--line);
  background: transparent;
  cursor: pointer;
}
.total {
  font-family: var(--cond);
  font-size: 16px;
  font-weight: 700;
}
</style>
