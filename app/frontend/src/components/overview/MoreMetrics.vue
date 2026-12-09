<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, ref} from 'vue'
import type {Metrics, Overview} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import HelpMark from '../HelpMark.vue'
import PeriodSwitch from './PeriodSwitch.vue'
import {day, range, rub, signedPercent, signedRub, tone} from '../../format'

// Панель справа поверх окна: показатели, которым не место на главном экране.
// Все — за выбранный период и выбранные счета, с первого дня периода; от индекса не зависят. Цифры считает Go.
// Период здесь тот же, что в шапке (v-model:period): смена пересчитывает весь «Обзор», и панель тоже.
// Даты периода — из сводки overview, accountsLabel — выбор счетов словами, как на кнопке «Счета».
// stale — новые цифры после смены периода или счетов ещё грузятся: старые приглушены.
const props = defineProps<{metrics: Metrics | null; overview: Overview | null; accountsLabel: string; stale?: boolean}>()
const period = defineModel<string>('period', {required: true})

const feesHelp = computed(() => {
  const p = props.metrics
  const base = 'Все комиссии брокера за период.'
  return p ? `${base} За сделки: ${signedRub(p.tradeFees)} ₽, без бумаги (обслуживание и прочее): ${signedRub(p.accountFees)} ₽.` : base
})
const taxesHelp = computed(() => {
  const p = props.metrics
  const base = 'Все налоги за период. Возвраты и исправления с плюсом.'
  return p ? `${base} С дивидендов: ${signedRub(p.incomeTaxes)} ₽, НДФЛ и прочие: ${signedRub(p.otherTaxes)} ₽.` : base
})
// Просадка, Калмар и годовой TWR — по росту портфеля (TWR) с накануне периода, до налогов.
// MWR, годовой TWR и Калмар пустые на отрезке короче года: тогда «—».
const drawdownHelp = computed(() => {
  const base = 'Самое сильное падение портфеля: от лучшего момента до худшего дня после него. Считается до налогов.'
  const p = props.metrics
  if (!p) return base
  if (!p.drawdownPeak) return `${base} Падений не было.`
  const back = p.drawdownRecovered
    ? `Вернулся к тому уровню ${day(p.drawdownRecovered)}.`
    : 'До того уровня портфель ещё не вернулся.'
  return `${base} Худший день ${day(p.drawdownTrough)}: портфель был на ${rub(p.drawdown.replace('-', ''))} % ниже, чем в лучший момент ${day(p.drawdownPeak)}. ${back}`
})
const calmarHelp = computed(() => {
  const base =
    'Сколько годовой доходности приходится на каждый процент самого сильного падения. ' +
    'Больше 1: хорошо, меньше 0,5: падения были тяжёлыми для такой доходности. Считается за периоды от года, до налогов.'
  const p = props.metrics
  return p?.calmar ? `${base} ${signedPercent(p.twrAnnual, ' %')} в год / ${rub(p.drawdown.replace('-', ''))} % просадки.` : base
})
const emit = defineEmits<{close: []}>()

const closeButton = ref<HTMLButtonElement | null>(null)

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') emit('close')
}
onMounted(() => {
  document.addEventListener('keydown', onKey)
  closeButton.value?.focus()
})
onBeforeUnmount(() => document.removeEventListener('keydown', onKey))
</script>

<template>
  <div class="backdrop" @click="emit('close')"></div>
  <aside class="panel" role="dialog" aria-modal="true" aria-labelledby="more-title">
    <div class="head">
      <h2 id="more-title" class="label">Другие показатели</h2>
      <button ref="closeButton" type="button" class="close" aria-label="Закрыть" @click="emit('close')">
        <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
          <path d="M2 2l8 8M10 2l-8 8" stroke="var(--fg)" stroke-width="1.6" />
        </svg>
      </button>
    </div>

    <div class="metric">
      <span class="label">Период</span>
      <PeriodSwitch v-model="period" short :asOf="overview?.asOf" />
      <span class="note muted">
        <template v-if="overview">{{ range(overview.from, overview.asOf) }}</template><template v-if="overview && accountsLabel"> · </template>{{ accountsLabel }}
      </span>
    </div>

    <div class="metric data" :class="{stale}">
      <span class="label">MWR, годовых <HelpMark text="Доходность ваших денег в год с учётом того, когда вы пополняли и выводили. Считается за периоды от года. Удержанные налоги считаются выводом денег." /></span>
      <span class="number data" :class="tone(metrics?.mwr)">{{ metrics?.mwr ? signedPercent(metrics.mwr) : '—' }}</span>
      <span class="note muted">на ваши деньги</span>
    </div>

    <div class="metric data" :class="{stale}">
      <span class="label">TWR, годовых <HelpMark text="Рост портфеля в пересчёте на год без влияния пополнений и выводов. Считается за периоды от года, до налогов." /></span>
      <span class="number data" :class="tone(metrics?.twrAnnual)">{{ metrics?.twrAnnual ? signedPercent(metrics.twrAnnual) : '—' }}</span>
      <span class="note muted">без пополнений и выводов</span>
    </div>

    <div class="metric data" :class="{stale}">
      <span class="label">Комиссии <HelpMark :text="feesHelp" /></span>
      <span class="number data">{{ metrics ? `${signedRub(metrics.fees)} ₽` : '—' }}</span>
    </div>

    <div class="metric data" :class="{stale}">
      <span class="label">Налоги <HelpMark :text="taxesHelp" /></span>
      <span class="number data">{{ metrics ? `${signedRub(metrics.taxes)} ₽` : '—' }}</span>
    </div>

    <div class="metric data" :class="{stale}">
      <span class="label">Макс. просадка <HelpMark :text="drawdownHelp" /></span>
      <span class="number data" :class="tone(metrics?.drawdown)">{{ signedPercent(metrics?.drawdown) }}</span>
      <span v-if="metrics?.drawdownTrough" class="note muted">{{ day(metrics.drawdownTrough) }}</span>
      <span v-else-if="metrics" class="note muted">Падений не было</span>
    </div>

    <div class="metric data" :class="{stale}">
      <span class="label">Коэффициент Калмара <HelpMark :text="calmarHelp" /></span>
      <span class="number data">{{ metrics?.calmar ? rub(metrics.calmar) : '—' }}</span>
    </div>
  </aside>
</template>

<style scoped>
.backdrop {
  position: fixed;
  inset: 0;
  z-index: 50;
  background: rgba(0, 0, 0, .45);
}
.panel {
  position: fixed;
  top: 0;
  right: 0;
  bottom: 0;
  z-index: 51;
  width: min(360px, 100%);
  display: flex;
  flex-direction: column;
  gap: 1px;
  background: var(--line);
  border-left: 1px solid var(--line);
  box-shadow: -16px 0 40px rgba(0, 0, 0, .35);
  --wails-draggable: no-drag;
}
.head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-height: 50px;
  padding: 0 12px 0 16px;
  background: var(--panel);
}
h2 {
  margin: 0;
}
.close {
  width: 34px;
  height: 34px;
  display: flex;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--line);
  background: transparent;
  cursor: pointer;
}
.metric {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 12px 16px;
  background: var(--panel);
}
.metric:last-child {
  flex: 1;
}
.number {
  font-family: var(--cond);
  font-size: 28px;
  font-weight: 600;
  line-height: 1;
}
.note {
  font-size: 12px;
}
</style>