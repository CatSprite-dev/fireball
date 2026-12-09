<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {PortfolioService} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import type {Account} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import {dataVersion, errorText} from '../../data'
import {vTip} from '../../tip'

// Выбранные счета живут в шапке: фильтр только сообщает о каждом изменении.
// label — то же, что на кнопке («7 счетов из 10»), для строки периода; пока счетов нет — пусто.
const emit = defineEmits<{change: [accountIDs: string[]]; label: [text: string]}>()

const accounts = ref<Account[]>([])
const selected = ref<string[]>([])
const error = ref('')
const open = ref(false)
const root = ref<HTMLElement | null>(null)

const opened = computed(() => accounts.value.filter(a => !a.closed))
const closed = computed(() => accounts.value.filter(a => a.closed))

// Закрытые счета по умолчанию не отмечены.
function allOpen() {
  selected.value = opened.value.map(a => a.id)
}

// Счета запрашиваются при открытии и после каждого нового снимка данных. Выбор сохраняется:
// отмеченные счета, которые остались, остаются отмеченными; при первой загрузке — все открытые.
async function load() {
  if (dataVersion.value === 0) return
  try {
    const fresh = (await PortfolioService.Accounts()) ?? []
    const first = accounts.value.length === 0
    accounts.value = fresh
    error.value = ''
    if (first) {
      allOpen()
      return
    }
    const kept = selected.value.filter(id => fresh.some(a => a.id === id))
    if (kept.length !== selected.value.length) selected.value = kept
  } catch (e) {
    error.value = errorText(e)
  }
}

onMounted(() => document.addEventListener('mousedown', closeOutside))
onBeforeUnmount(() => document.removeEventListener('mousedown', closeOutside))
watch(dataVersion, load, {immediate: true})

function closeOutside(e: MouseEvent) {
  if (open.value && root.value && !root.value.contains(e.target as Node)) open.value = false
}

watch(selected, ids => emit('change', [...ids]))

// «3 счёта», «5 счетов», «21 счёт».
function plural(n: number): string {
  const tens = n % 100, ones = n % 10
  if (tens >= 11 && tens <= 14) return `${n} счетов`
  if (ones === 1) return `${n} счёт`
  if (ones >= 2 && ones <= 4) return `${n} счёта`
  return `${n} счетов`
}

const summary = computed(() => {
  if (error.value) return 'Ошибка'
  if (accounts.value.length === 0) return 'Загружаю…'
  if (selected.value.length === 0) return 'Не выбраны'
  if (selected.value.length === 1) return accounts.value.find(a => a.id === selected.value[0])?.name ?? ''
  return plural(selected.value.length)
})

// Все подписи, которые может показать кнопка при этих счетах: невидимые, по самой длинной ширина
// кнопки, чтобы смена выбора не меняла раскладку шапки. Название счёта шире 120px в ширину не идёт
// и обрезается многоточием, полное в подсказке.
const sizes = computed(() => {
  const all = ['Загружаю…', 'Ошибка', 'Не выбраны', ...accounts.value.map(a => a.name)]
  for (let n = 2; n <= accounts.value.length; n++) all.push(plural(n))
  return all
})

watch(() => (accounts.value.length ? `${summary.value} из ${accounts.value.length}` : ''), text => emit('label', text), {immediate: true})
</script>

<template>
  <div ref="root" class="filter" @keydown.esc="open = false">
    <button type="button" class="toggle" aria-haspopup="true" :aria-expanded="open" v-tip="error || undefined" @click="open = !open">
      <span class="label">Счета</span>
      <span class="summary-box">
        <span v-for="(text, i) in sizes" :key="i" class="summary ghost" aria-hidden="true">{{ text }}</span>
        <span class="summary current" v-tip.overflow="summary">{{ summary }}</span>
      </span>
      <span v-if="accounts.length" class="count">из {{ accounts.length }}</span>
      <svg width="10" height="10" viewBox="0 0 12 12" aria-hidden="true">
        <path d="M2.5 4.5l3.5 3.5 3.5-3.5" fill="none" stroke="var(--fg)" stroke-width="1.6" />
      </svg>
    </button>

    <div v-if="open" class="popup">
      <div class="head">
        <span class="label">Открытые</span>
        <span class="actions">
          <button type="button" @click="allOpen">Все открытые</button>
          <button type="button" @click="selected = []">Сбросить</button>
        </span>
      </div>
      <label v-for="a in opened" :key="a.id" class="item">
        <input type="checkbox" :value="a.id" v-model="selected" />
        <span>{{ a.name }}</span>
      </label>

      <template v-if="closed.length">
        <div class="label section">Закрытые · не учитываются, пока не отмечены</div>
        <label v-for="a in closed" :key="a.id" class="item muted">
          <input type="checkbox" :value="a.id" v-model="selected" />
          <span>{{ a.name }}</span>
        </label>
      </template>
      <div class="bottom"></div>
    </div>
  </div>
</template>

<style scoped>
.filter {
  position: relative;
}
.toggle {
  height: 36px;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 0 12px;
  border: 1px solid var(--line);
  background: transparent;
  cursor: pointer;
}
.summary-box {
  display: grid;
  text-align: left;
}
.summary {
  grid-area: 1 / 1;
  overflow: hidden;
  text-overflow: ellipsis;
  font-weight: 600;
  white-space: nowrap;
}
.ghost {
  max-width: 120px;
  visibility: hidden;
}
/* Ширину задают только невидимые подписи: текущая в неё вписывается. */
.current {
  width: 0;
  min-width: 100%;
}
.count {
  font-family: var(--cond);
  font-size: 12px;
  color: var(--muted);
}
.popup {
  position: absolute;
  top: 40px;
  right: 0;
  z-index: 40;
  width: 320px;
  background: var(--panel);
  border: 1px solid var(--fg);
  box-shadow: 0 16px 40px rgba(0, 0, 0, .35);
}
.head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 8px 12px;
  border-bottom: 1px solid var(--line);
}
.actions {
  display: flex;
  gap: 6px;
}
.actions button {
  height: 26px;
  padding: 0 8px;
  border: 1px solid var(--line);
  background: transparent;
  font-size: 12px;
  cursor: pointer;
}
.item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 7px 12px;
  cursor: pointer;
}
.item input {
  width: 15px;
  height: 15px;
  margin: 0;
  accent-color: var(--fg);
}
.section {
  padding: 8px 12px 4px;
  border-top: 1px solid var(--line);
}
.bottom {
  height: 6px;
}
</style>
