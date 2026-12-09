<script setup lang="ts">
import {computed} from 'vue'
import type {Comparison, Overview, Point, ValueChart} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import HelpMark from '../HelpMark.vue'
import {day, range, rub, signedPercent, signedRub, tone} from '../../format'
import type {ChartMode} from './chartMode'
import {indexInfo} from '../../indexes'

// Панель справа от графика: три строки итогов выбранного графика — «моё», «эталон», «дельта».
// Цифры страница передаёт готовыми; окно их только показывает.
// «Стоимость» — из value, от индекса не зависит; остальные режимы — сравнение с индексом.
const props = defineProps<{
  mode: ChartMode
  value: ValueChart | null
  valueError: string
  comparison: Comparison | null
  comparisonError: string
  overview: Overview | null
  index: string
}>()
defineEmits<{more: []}>()

const first = (points: Point[] | null | undefined) => points?.[0]
const last = (points: Point[] | null | undefined) => points?.[points.length - 1]

// color — цвет числа: me — как линия портфеля, bench — как линия индекса и призрака, fg — нейтральный,
// pos/neg/muted — по знаку разницы. square — квадратик перед подписью: цвет линии, пустой или пунктирный.
type Row = {label: string; sub: string; value: string; color: string; square: 'me' | 'bench' | 'empty' | 'dashed'; help: string}
// from — первый день графика для заголовка: начало периода или начало сравнения, если индекс есть только позже.
type Block = {from: string | undefined; unit: string; rows: Row[]}

const block = computed<Block>(() => {
  const c = props.comparison
  const v = props.value
  const i = indexInfo(props.index)
  switch (props.mode) {
    case 'vsIndex': {
      // Подпись — день начала периода или первый день индекса, если он позже. Первая точка линий обычно
      // на день раньше (рост считается от стоимости накануне), её дату не показываем.
      const from = c?.compareFrom || c?.from
      return {
        from,
        unit: 'в %',
        rows: [
          {label: 'Портфель, TWR', sub: `с ${day(from)}`, value: signedPercent(last(c?.twr)?.value), color: 'me', square: 'me', help: 'Насколько вырос портфель с начала графика без влияния пополнений и выводов. Удержанные налоги считаются выводом денег.'},
          {label: i.label, sub: `с ${day(from)}`, value: signedPercent(last(c?.index)?.value), color: 'bench', square: 'bench', help: `Насколько вырос ${i.of} за то же время.`},
          {label: 'Против индекса', sub: 'портфель − индекс', value: signedPercent(c?.vsIndex, ' п.п.'), color: tone(c?.vsIndex), square: 'empty', help: 'На сколько процентных пунктов портфель обогнал индекс или отстал от него.'},
        ],
      }
    }
    case 'shadowTrades': {
      const diff = c?.shadowTrades.diff
      const ahead = Number(diff) > 0 ? 'бумаги обогнали индекс' : Number(diff) < 0 ? 'бумаги отстали от индекса' : 'бумаги − призрак'
      return {
        from: first(c?.shadowTrades.actual)?.date,
        unit: 'в рублях',
        rows: [
          {label: 'Бумаги', sub: `стоимость на ${day(last(c?.shadowTrades.actual)?.date)}`, value: rub(last(c?.shadowTrades.actual)?.value), color: 'me', square: 'me', help: 'Сколько стоят ваши акции, облигации и фонды на последнюю дату.'},
          {label: `Призрак ${i.in}`, sub: 'те же сделки в индексе', value: rub(last(c?.shadowTrades.shadow)?.value), color: 'bench', square: 'bench', help: `Сколько стоили бы бумаги, если бы те же покупки и продажи шли ${i.in}.`},
          {label: 'Дельта', sub: ahead, value: signedRub(diff), color: tone(diff), square: 'empty', help: 'Насколько ваши бумаги дороже или дешевле призрака.'},
        ],
      }
    }
    case 'shadowDeposits':
      return {
        from: first(c?.shadowDeposits.actual)?.date,
        unit: 'в рублях',
        rows: [
          {label: 'Портфель', sub: `стоимость на ${day(last(c?.shadowDeposits.actual)?.date)}`, value: rub(last(c?.shadowDeposits.actual)?.value), color: 'me', square: 'me', help: 'Стоимость выбранных счетов на последнюю дату.'},
          {label: 'Призрак пополнений', sub: 'все пополнения сразу в индекс', value: rub(last(c?.shadowDeposits.shadow)?.value), color: 'bench', square: 'bench', help: `Сколько было бы, если бы все пополнения и выводы сразу шли ${i.in}.`},
          {label: 'Дельта', sub: 'портфель − призрак', value: signedRub(c?.shadowDeposits.diff), color: tone(c?.shadowDeposits.diff), square: 'empty', help: 'Насколько портфель больше или меньше призрака.'},
        ],
      }
    case 'value':
      return {
        from: first(v?.points)?.date,
        unit: 'в рублях',
        rows: [
          {label: 'На начало периода', sub: `на ${day(v?.startDate)}`, value: rub(v?.start), color: 'fg', square: 'me', help: 'Стоимость счетов накануне первого дня периода.'},
          {label: 'Пополнения − выводы', sub: 'за период', value: rub(props.overview?.invested), color: 'fg', square: 'dashed', help: 'То же, что «Вложено» в сводке.'},
          {label: 'На конец периода', sub: `на ${day(last(v?.points)?.date)}`, value: rub(last(v?.points)?.value), color: 'fg', square: 'me', help: 'Стоимость счетов на последнюю дату.'},
        ],
      }
  }
  return {from: undefined, unit: '', rows: []}
})

const error = computed(() => (props.mode === 'value' ? props.valueError : props.comparisonError))
</script>

<template>
  <div class="column">
    <div class="row">
      <span class="caption">
        <span class="label">Итог за период</span>
        <!-- Пока данных нет, дат нет: строку не показываем. -->
        <span v-if="block.from && overview?.asOf" class="muted">{{ range(block.from, overview.asOf) }} · {{ block.unit }}</span>
      </span>
    </div>

    <p v-if="error" class="row error">{{ error }}</p>

    <div v-for="(r, n) in block.rows" :key="n" class="row value-row data">
      <span class="caption">
        <span class="label title">
          <span :class="['square', r.square]" aria-hidden="true"></span>{{ r.label }}<HelpMark :text="r.help" />
        </span>
        <span class="sub muted">{{ r.sub }}</span>
      </span>
      <span :class="['number', 'data', r.color]">{{ r.value }}</span>
    </div>

    <p v-if="mode !== 'value'" class="row muted">{{ indexInfo(index).note }}</p>

    <button type="button" class="more label" @click="$emit('more')">
      Другие показатели<span aria-hidden="true">›</span>
    </button>
  </div>
</template>

<style scoped>
.column {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 1px;
  background: var(--line);
}
.row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin: 0;
  padding: 12px 18px;
  background: var(--panel);
}
.value-row {
  flex: 1;
  min-height: 96px;
}
.caption {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.title {
  display: flex;
  align-items: center;
  gap: 8px;
  white-space: nowrap;
}
.sub {
  font-size: 12px;
}
.square {
  flex: none;
  width: 10px;
  height: 10px;
  border: 1px solid var(--muted);
}
.square.me {
  background: var(--me);
  border-color: var(--me);
}
.square.bench {
  background: var(--bench);
  border-color: var(--bench);
}
.square.dashed {
  border-style: dashed;
}
.error {
  color: var(--neg);
}
/* Один размер во всех режимах и строках: «−1 234 567,89» влезает рядом с подписью в окне шириной 1000. */
.number {
  font-family: var(--cond);
  font-size: 26px;
  font-weight: 600;
  line-height: 1;
  white-space: nowrap;
}
.me {
  color: var(--me);
}
.bench {
  color: var(--bench);
}
.fg {
  color: var(--fg);
}
.more {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-height: 48px;
  padding: 0 18px;
  border: 0;
  background: var(--panel);
  color: var(--fg);
  cursor: pointer;
  text-align: left;
}
</style>
