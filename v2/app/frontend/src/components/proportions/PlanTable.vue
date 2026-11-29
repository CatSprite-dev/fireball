<script setup lang="ts">
import {computed} from 'vue'
import type {ProportionRow, Proportions} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import SecurityAvatar from '../SecurityAvatar.vue'
import {currencyHint, currencySign} from '../../currency'
import {showPercent} from '../../percent'
import {day, rub, signedRub} from '../../format'

// План Пропорций: что купить и продать. Всё посчитано в Go, окно только показывает.
// «Сейчас» и «После» — доли от всего счёта; «Цель» — как задано в целях.
// stale — цели или деньги уже поменялись, а план ещё прежний: он виден бледнее.
const props = defineProps<{plan: Proportions | null; error: string; waiting: string; stale: boolean}>()

const rows = computed(() => props.plan?.rows ?? [])

// Почему плана нет: доли не в сумме 100 % или у кого-то ещё нет цены.
const reason = computed(() => {
  const p = props.plan
  if (!p || p.planned) return ''
  if (rows.value.length === 0) return 'Добавьте бумаги в цели'
  if (Number(p.total) !== 100) return `Итого ${showPercent(p.total)} %: доли целей должны давать 100 %`
  const missing = rows.value.filter(r => r.noPrice).map(r => r.ticker)
  return missing.length ? `Нет цены у ${missing.join(', ')}: загружаю` : ''
})

function lots(r: ProportionRow): string {
  if (!props.plan?.planned) return '—'
  return r.lots > 0 ? `+${r.lots}` : r.lots < 0 ? `−${-r.lots}` : '0'
}
function lotsTone(r: ProportionRow): string {
  return r.lots > 0 ? 'pos' : r.lots < 0 ? 'neg' : 'muted'
}
function percent(s: string): string {
  return s ? `${rub(s)} %` : '—'
}
</script>

<template>
  <section class="plan" aria-label="План">
    <div class="head">
      <h2 class="label">План</h2>
      <span v-if="stale" class="muted">Пересчитываю…</span>
    </div>

    <p v-if="error" class="message error">{{ error }}</p>
    <p v-else-if="waiting" class="message muted">{{ waiting }}</p>
    <p v-else-if="!plan" class="message muted">Загружаю…</p>

    <template v-else>
      <div v-if="rows.length" class="scroll" :class="{stale}">
        <table>
          <thead>
            <tr>
              <th class="label">Бумага</th>
              <th class="label num" title="Доля от всего счёта сегодня">Сейчас</th>
              <th class="label num" title="Доля, которую вы задали в целях">Цель</th>
              <th class="label num">Лоты</th>
              <th class="label num">Сумма, ₽</th>
              <th class="label num" title="Доля от всего счёта после плана">После</th>
              <th class="label num">Цена лота, ₽</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in rows" :key="r.uid">
              <td class="security">
                <span class="line">
                  <SecurityAvatar :logo="r.logo" :name="r.name" :ticker="r.ticker" :color="r.color" />
                  <span class="name">{{ r.name || r.ticker }}</span>
                  <span class="ticker">{{ r.ticker }}</span>
                  <span class="currency" :title="r.currency">{{ currencySign(r.currency) }}</span>
                </span>
                <span v-if="r.currency && r.currency !== 'RUB'" class="hint">{{ currencyHint(r.currency) }}</span>
              </td>
              <td class="num muted">{{ percent(r.share) }}</td>
              <td class="num">{{ r.target ? `${showPercent(r.target)} %` : '—' }}</td>
              <td class="num strong" :class="lotsTone(r)">{{ lots(r) }}</td>
              <td class="num" :class="lotsTone(r)">{{ plan.planned ? signedRub(r.amount) : '—' }}</td>
              <td class="num">{{ percent(r.shareAfter) }}</td>
              <td v-if="r.noPrice" class="num muted">загружаю цену</td>
              <td v-else class="num">
                {{ rub(r.lotPrice) }}
                <span class="date">от {{ day(r.priceDate) }}</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <p v-if="reason" class="message reason">{{ reason }}</p>
      <div v-else-if="plan.planned" class="totals" :class="{stale}">
        <span><span class="label">Вложено</span> <span class="sum">{{ rub(plan.invested) }} ₽</span></span>
        <span><span class="label">Остаток</span> <span class="sum">{{ rub(plan.leftover) }} ₽</span></span>
      </div>
      <p v-if="plan.excluded?.length" class="message muted excluded">Не участвуют: {{ plan.excluded.join(', ') }}</p>
    </template>
  </section>
</template>

<style scoped>
.plan {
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
.message {
  margin: 0;
  padding: 12px 18px;
}
.error {
  color: var(--neg);
}
.reason, .excluded {
  border-top: 1px solid var(--line);
}
.scroll {
  overflow-x: auto;
}
.stale {
  opacity: 0.5;
}
table {
  width: 100%;
  min-width: 860px;
  border-collapse: collapse;
}
th, td {
  padding: 10px 14px;
  text-align: left;
  white-space: nowrap;
}
th {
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
.security {
  max-width: 360px;
}
.line {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}
.name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  font-family: var(--sans);
  font-size: 15px;
  font-weight: 600;
}
.ticker {
  font-size: 12px;
  color: var(--muted);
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
  margin: 4px 0 0 34px;
  font-family: var(--sans);
  font-size: 12px;
  white-space: normal;
}
.strong {
  font-weight: 600;
}
.date {
  margin-left: 6px;
  font-size: 12px;
  color: var(--muted);
}
.totals {
  display: flex;
  gap: 32px;
  padding: 12px 18px;
}
.sum {
  margin-left: 6px;
  font-family: var(--cond);
  font-size: 16px;
  font-weight: 700;
}
</style>
