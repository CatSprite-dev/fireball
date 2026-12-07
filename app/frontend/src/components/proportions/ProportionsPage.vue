<script setup lang="ts">
import {computed, onBeforeUnmount, ref, watch} from 'vue'
import {PortfolioService} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import type {Account, Proportions, Target} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import ProportionsTable from './ProportionsTable.vue'
import {rowID, type TargetRow} from './targetRow'
import {normalizePercent, validPercent} from '../../percent'
import {rub} from '../../format'
import {dataFailures, dataVersion, errorText} from '../../data'

// Вкладка «Пропорции»: цели одного счёта и план, как к ним приблизиться. Счёт выбирается здесь,
// не в шапке. Всё считает Go; окно хранит то, что человек вводит, и показывает план.

const accounts = ref<Account[]>([])
const accountID = ref('')
const accountsError = ref('')

// Открытые счета — после каждого нового снимка данных. Выбранный счёт остаётся, пока он есть.
watch(dataVersion, async () => {
  if (dataVersion.value === 0) return
  try {
    accounts.value = ((await PortfolioService.Accounts()) ?? []).filter(a => !a.closed)
    accountsError.value = ''
    if (!accounts.value.some(a => a.id === accountID.value)) accountID.value = accounts.value[0]?.id ?? ''
  } catch (e) {
    accountsError.value = errorText(e)
  }
}, {immediate: true})

// Цели. Пока человек вводит, главное — то, что в окне: строки берутся из Go только при смене счёта,
// а после новых данных из Go обновляется лишь то, как бумага выглядит (логотип мог докачаться).
const rows = ref<TargetRow[]>([])
const targetsError = ref('')
const saveError = ref('')

function toRow(t: Target): TargetRow {
  return {id: rowID(), key: t.key, uid: t.uid, ticker: t.ticker, name: t.name, logo: t.logo, color: t.color, currency: t.currency, weight: t.weight}
}

let loadedFor = ''
let targetsRequest = 0
watch([accountID, dataVersion], async ([id]) => {
  if (id === '' || dataVersion.value === 0) return
  const current = ++targetsRequest
  try {
    const fresh = ((await PortfolioService.Targets(id)) ?? []).map(toRow)
    if (current !== targetsRequest || id !== accountID.value) return
    targetsError.value = ''
    if (loadedFor !== id) {
      loadedFor = id
      rows.value = fresh
      return
    }
    rows.value = rows.value.map(r => {
      const f = fresh.find(t => t.uid === r.uid)
      return f ? {...r, ticker: f.ticker, name: f.name, logo: f.logo, color: f.color, currency: f.currency} : r
    })
  } catch (e) {
    if (current === targetsRequest) targetsError.value = errorText(e)
  }
}, {immediate: true})

// Сохранение — через 500 мс после последнего изменения; при смене счёта — сразу, для прежнего счёта.
// Строки без бумаги не сохраняются. Пока есть неверная доля, не сохраняется ничего: Go её не примет.
// changed — изменения есть, а план их ещё не учёл: план пересчитается по data:updated после сохранения.
const changed = ref(false)
let saveTimer: ReturnType<typeof setTimeout> | undefined
let saveFor = ''
let saving: Promise<void> = Promise.resolve()
let awaitingData = false

function edit(next: TargetRow[]) {
  rows.value = next
  changed.value = true
  recalcFailed.value = false
  saveFor = accountID.value
  clearTimeout(saveTimer)
  saveTimer = setTimeout(save, 500)
}

function save() {
  clearTimeout(saveTimer)
  saveTimer = undefined
  const id = saveFor
  if (id === '' || rows.value.some(r => !validPercent(r.weight))) return
  const list = rows.value.filter(r => r.uid !== '').map(r => ({key: r.key, uid: r.uid, weight: normalizePercent(r.weight)}))
  saving = saving.then(async () => {
    try {
      await PortfolioService.SetTargets(id, list)
      saveError.value = ''
      awaitingData = true
    } catch (e) {
      saveError.value = errorText(e)
      changed.value = false
    }
  })
}

watch(accountID, (_, old) => {
  if (saveTimer !== undefined && old) save()
  changed.value = false
})
onBeforeUnmount(() => {
  if (saveTimer !== undefined) save()
})

// Новые данные после сохранения — план теперь знает новые цели. Если человек успел изменить
// что-то ещё, ждём и следующего сохранения.
// recalcFailed — собрать данные после сохранения не удалось (data:failed): «Пересчитываю…» снимается,
// вместо него просьба обновить данные; снимается новыми данными или новой правкой.
const recalcFailed = ref(false)
watch(dataVersion, () => {
  recalcFailed.value = false
  if (awaitingData && saveTimer === undefined) {
    awaitingData = false
    changed.value = false
  }
})
watch(dataFailures, () => {
  if (awaitingData && saveTimer === undefined) {
    awaitingData = false
    changed.value = false
    recalcFailed.value = true
  }
})

// Деньги: свободные рубли счёта у брокера или своя сумма. Сумма уходит в Go строкой, как введена.
const moneyMode = ref<'free' | 'custom'>('free')
const amount = ref('')
const allowSells = ref(false)

const debouncedAmount = ref('')
let amountTimer: ReturnType<typeof setTimeout> | undefined
watch(amount, a => {
  clearTimeout(amountTimer)
  amountTimer = setTimeout(() => (debouncedAmount.value = a), 300)
})

const plan = ref<Proportions | null>(null)
const planError = ref('')
const freeCash = ref('')

// План — при смене счёта, денег, галочки и по data:updated (в том числе после сохранения целей).
// Свободные деньги — тот же расчёт с пустой суммой: Go берёт их у брокера.
let planRequest = 0
watch([accountID, moneyMode, debouncedAmount, allowSells, dataVersion], async ([id, mode, sum, sells], old) => {
  if (id === '' || dataVersion.value === 0) return
  const current = ++planRequest
  if (!old || id !== old[0]) {
    plan.value = null
    freeCash.value = ''
  }
  try {
    const custom = mode === 'custom'
    const [result, free] = await Promise.all([
      custom && sum.trim() !== '' ? PortfolioService.Proportions(id, sum, sells) : null,
      PortfolioService.Proportions(id, '', sells),
    ])
    if (current !== planRequest) return
    freeCash.value = free.cash
    plan.value = custom ? result : free
    planError.value = ''
  } catch (e) {
    if (current === planRequest) planError.value = errorText(e)
  }
}, {immediate: true})

const waiting = computed(() => (moneyMode.value === 'custom' && debouncedAmount.value.trim() === '' ? 'Введите сумму' : ''))
const stale = computed(() => changed.value || (moneyMode.value === 'custom' && amount.value !== debouncedAmount.value))
</script>

<template>
  <div class="page">
    <section class="controls" aria-label="Счёт и деньги">
      <label class="cell">
        <span class="label">Счёт</span>
        <select v-model="accountID" class="select" :disabled="accounts.length === 0">
          <option v-if="accounts.length === 0" value="">{{ accountsError ? 'Ошибка' : 'Загружаю…' }}</option>
          <option v-for="a in accounts" :key="a.id" :value="a.id">{{ a.name }}</option>
        </select>
        <span class="free">Свободно: <strong>{{ freeCash ? `${rub(freeCash)} ₽` : '—' }}</strong></span>
      </label>

      <div class="cell money" role="radiogroup" aria-label="Деньги">
        <span class="label">Деньги</span>
        <label class="choice"><input v-model="moneyMode" type="radio" value="free" /> Свободные деньги</label>
        <label class="choice">
          <input v-model="moneyMode" type="radio" value="custom" /> Своя сумма
        </label>
        <input
          v-model="amount"
          type="text"
          inputmode="decimal"
          :class="['amount', {off: moneyMode !== 'custom'}]"
          placeholder="0"
          aria-label="Своя сумма, ₽"
          @focus="moneyMode = 'custom'"
        />
        <span class="muted">₽</span>
      </div>

      <label class="cell choice">
        <input v-model="allowSells" type="checkbox" /> Разрешить продажи
      </label>
    </section>

    <p v-if="accountsError" class="message error">{{ accountsError }}</p>
    <p v-if="targetsError" class="message error">{{ targetsError }}</p>
    <p v-if="saveError" class="message error">Цели не сохранились: {{ saveError }}</p>

    <ProportionsTable
      v-if="accountID"
      :accountID="accountID"
      :rows="rows"
      :plan="plan"
      :error="planError"
      :waiting="waiting"
      :stale="stale"
      :failed="recalcFailed ? 'Не удалось пересчитать, попробуйте обновить данные' : ''"
      @change="edit"
    />

    <footer class="notes muted">
      <p>Цены: по последнему обновлению данных, комиссия брокера не учтена. Перед покупкой сверьтесь с ценой в приложении брокера.</p>
      <p>Расчёт показывает, как приблизиться к вашим целевым долям. Не является индивидуальной инвестиционной рекомендацией.</p>
    </footer>
  </div>
</template>

<style scoped>
.page {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.controls {
  display: flex;
  flex-wrap: wrap;
  gap: 1px;
  background: var(--line);
  border: 1px solid var(--line);
}
.cell {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
  min-height: 56px;
  padding: 8px 18px;
  background: var(--panel);
}
.cell:first-child {
  flex: 1 1 auto;
}
.select {
  height: 36px;
  min-width: 200px;
  padding: 0 8px;
  border: 1px solid var(--line);
  border-radius: 0;
  background: var(--panel);
  color: var(--fg);
  font: inherit;
  font-size: 14px;
  font-weight: 600;
}
.free {
  font-family: var(--cond);
  font-size: 15px;
  white-space: nowrap;
}
.free strong {
  font-weight: 700;
}
.choice {
  display: flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
  white-space: nowrap;
}
.choice input {
  width: 16px;
  height: 16px;
  margin: 0;
  accent-color: var(--fg);
}
.amount {
  width: 140px;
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
.amount:focus {
  border-color: var(--fg);
}
.amount.off {
  opacity: 0.5;
}
.message {
  margin: 0;
}
.error {
  color: var(--neg);
}
.notes {
  font-size: 12px;
}
.notes p {
  margin: 0 0 4px;
}
</style>
