// Графики карточки бумаги: цена с дорожкой сделок и стоимость позиции. Без DOM: окно передаёт ширину
// графика цены и цвета, отсюда — готовые настройки ECharts. Так их проверяет scripts/check-asset-chart.mjs.
import type {Asset, AssetOperation, Point} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import {day, signedRub} from '../../format'

export type Theme = {fg: string; muted: string; dim: string; line: string; panel: string; me: string; bench: string}

// Операции словами; незнакомый вид — как пришёл из Go.
const kinds: Record<string, string> = {
  buy: 'Покупка',
  sell: 'Продажа',
  coupon: 'Купон',
  dividend: 'Дивиденд',
  redemption: 'Погашение',
  amortization: 'Амортизация',
  tax: 'Налог',
  fee: 'Комиссия',
  variation_margin: 'Вариационная маржа',
  expiration: 'Экспирация',
}
export const kindName = (k: string) => kinds[k] ?? k

const quantity = new Intl.NumberFormat('ru-RU', {maximumFractionDigits: 6})
export const count = (s: string) => (s === '' ? '' : quantity.format(Number(s)))

const font = 'IBM Plex Sans Condensed'
const exact = new Intl.NumberFormat('ru-RU', {minimumFractionDigits: 2, maximumFractionDigits: 2})
const compact = new Intl.NumberFormat('ru-RU', {notation: 'compact', maximumFractionDigits: 2})
const minus = (s: string) => s.replace('-', '−')
const money = (v: number) => minus(exact.format(v))
const longDay = new Intl.DateTimeFormat('ru-RU', {day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC'})
const tipDay = (s: string | undefined) => (s ? longDay.format(new Date(`${s}T00:00:00Z`)).replace(' г.', '') : '')
const months = ['янв', 'фев', 'мар', 'апр', 'май', 'июн', 'июл', 'авг', 'сен', 'окт', 'ноя', 'дек']
function axisDay(value: number): string {
  const d = new Date(value)
  if (d.getDate() !== 1) return `${d.getDate()} ${months[d.getMonth()]}`
  if (d.getMonth() === 0) return `{year|${d.getFullYear()}}`
  return months[d.getMonth()]
}
const swatch = (c: string) => `<span style="display:inline-block;width:8px;height:8px;margin-right:6px;background:${c}"></span>`

type TooltipParam = {seriesName: string; color: string; value: [string, number | null]}
const toData = (points: Point[] | null | undefined): [string, number][] => (points ?? []).map(p => [p.date, Number(p.value)])

const DAY = 86_400_000
const toTime = (s: string) => Date.parse(`${s}T00:00:00Z`)
const toDate = (t: number) => new Date(t).toISOString().slice(0, 10)

// Отрезок оси — весь период: дни ряда стоимости, с накануне периода по сегодня. У цены, дорожки
// и стоимости один, даже если цена начинается позже (бумага новая).
export function span(a: Asset | null): {min: string; max: string} | null {
  const v = a?.values ?? []
  return v.length ? {min: v[0].date, max: v[v.length - 1].date} : null
}

// Ось дат. containShape: false — без него ECharts 6 расширяет ось со столбиками, чтобы столбик
// влез целиком, и дорожка сжимается к середине: дни расходятся с осью цены. Отрезок задан явно.
function timeAxis(theme: Theme, labels: boolean, range: {min: string; max: string} | null) {
  return {
    type: 'time',
    ...range,
    containShape: false,
    axisLine: {show: labels, lineStyle: {color: theme.line}},
    axisTick: {show: false},
    axisLabel: {
      show: labels,
      color: theme.muted,
      fontFamily: font,
      fontSize: 12,
      formatter: axisDay,
      hideOverlap: true,
      rich: {year: {color: theme.fg, fontFamily: font, fontSize: 12, fontWeight: 700}},
    },
    splitLine: {show: false},
  }
}
// Ось значений: шаг считается здесь (yScale) и задаётся оси явно, поэтому подписи известны заранее
// и их точность берётся от шага.
function valueAxis(theme: Theme, values: number[], parts: number) {
  const {formatter, ...range} = yScale(values, parts)
  return {
    type: 'value',
    ...range,
    axisLabel: {color: theme.muted, fontFamily: font, fontSize: 12, formatter},
    splitLine: {lineStyle: {color: theme.dim}},
  }
}

// Шаг и подписи оси Y на примерно parts отрезков. Шаг «круглый»: 1, 2 или 5 × 10ⁿ; край оси — кратный шагу.
// Дробных знаков у подписи столько, сколько у шага, поэтому соседние подписи различаются (999,6 и 999,8;
// 1 015 и 1 020). «тыс.» и «млн» — от 10 000, если подписи от сокращения не теряют знаков (не больше двух
// после запятой) и поэтому не совпадают; иначе число целиком.
export function yScale(values: number[], parts: number): {min?: number; max?: number; interval?: number; formatter: (v: number) => string} {
  const plain = (v: number) => minus(compact.format(v))
  if (!values.length) return {formatter: plain}
  let lo = Math.min(...values)
  let hi = Math.max(...values)
  if (lo === hi) {
    const pad = lo === 0 ? 1 : 10 ** (Math.floor(Math.log10(Math.abs(lo))) - 2)
    lo -= pad
    hi += pad
  }
  const rough = (hi - lo) / parts
  const exp = Math.floor(Math.log10(rough))
  const f = rough / 10 ** exp
  const step = (f <= 1 + 1e-9 ? 1 : f <= 2 + 1e-9 ? 2 : f <= 5 + 1e-9 ? 5 : 10) * 10 ** exp
  const digits = (x: number) => Math.max(0, -Math.floor(Math.log10(x) + 1e-9))
  const decimals = digits(step)
  const round = (x: number) => Number(x.toFixed(decimals))
  const min = round(Math.floor(lo / step + 1e-9) * step)
  const max = round(Math.ceil(hi / step - 1e-9) * step)
  const fixed = (d: number) => new Intl.NumberFormat('ru-RU', {minimumFractionDigits: d, maximumFractionDigits: d})
  const full = (v: number) => (v === 0 ? '0' : minus(fixed(decimals).format(v)))
  let formatter = full
  const top = Math.max(Math.abs(min), Math.abs(max))
  for (const [unit, name] of [[1e6, 'млн'], [1e3, 'тыс.']] as const) {
    const d = digits(step / unit)
    if (top < 10_000 || top < unit || d > 2) continue
    const short = (v: number) => (v === 0 ? '0' : minus(`${fixed(d).format(v / unit)} ${name}`))
    if (formatter === full) formatter = short
  }
  return {min, max, interval: step, formatter}
}
function tooltipStyle(theme: Theme) {
  return {
    trigger: 'axis',
    backgroundColor: theme.panel,
    borderColor: theme.fg,
    borderRadius: 0,
    textStyle: {color: theme.fg, fontFamily: font, fontSize: 12},
    axisPointer: {type: 'line', lineStyle: {color: theme.muted}},
  }
}

// Стоимость позиции по дням на весь период.
export function valueOption(a: Asset | null, theme: Theme) {
  return {
    animation: false,
    textStyle: {fontFamily: font},
    grid: {...plot, top: 12, bottom: 28},
    xAxis: timeAxis(theme, true, span(a)),
    yAxis: valueAxis(theme, (a?.values ?? []).map(p => Number(p.value)), 4),
    tooltip: {
      ...tooltipStyle(theme),
      formatter: (params: TooltipParam[]) =>
        [tipDay(params[0]?.value[0]), ...params.map(p => `${swatch(p.color)}${p.seriesName}: <b>${money(Number(p.value[1]))} ₽</b>`)].join('<br>'),
    },
    series: [{name: 'Стоимость', type: 'line', showSymbol: false, color: theme.me, lineStyle: {width: 2}, data: toData(a?.values)}],
  }
}

// График цены: сверху цена, под ней дорожка сделок. Отступы слева и справа у всех сеток карточки одни и те же,
// без подгонки под подписи: outerBoundsMode 'none' (в ECharts 6 по умолчанию 'auto' сдвигает сетку, если подписи
// оси Y шире отступа, а у дорожки подписей Y нет — дни разошлись бы). PLOT_LEFT вмещает подписи вроде «151,7 тыс.».
// Высота всего графика цены — PRICE_CHART_HEIGHT, как была у цены без дорожки.
export const PLOT_LEFT = 64
export const PLOT_RIGHT = 18
const plot = {left: PLOT_LEFT, right: PLOT_RIGHT, outerBoundsMode: 'none'}
const PRICE_TOP = 10
const PRICE_HEIGHT = 118
const TRACK_TOP = PRICE_TOP + PRICE_HEIGHT + 8
const TRACK_HEIGHT = 34
export const PRICE_CHART_HEIGHT = 200

// Столбик на день, если на день приходится от 2px; иначе на неделю, иначе на месяц: столбики не сливаются.
export type Step = 'day' | 'week' | 'month'
function perDay(a: Asset | null, width: number): number {
  const s = span(a)
  if (!s) return 0
  return Math.max(width - PLOT_LEFT - PLOT_RIGHT, 0) / ((toTime(s.max) - toTime(s.min)) / DAY + 1)
}
export function stepOf(a: Asset | null, width: number): Step {
  const px = perDay(a, width)
  if (px >= 2) return 'day'
  if (px * 7 >= 2) return 'week'
  return 'month'
}

// Группа дня: [первый, последний] день группы внутри отрезка оси: сам день, неделя с понедельника или месяц.
function groupRange(date: string, step: Step, s: {min: string; max: string}): [string, string] {
  const t = toTime(date)
  const d = new Date(t)
  let start = t
  let end = t
  if (step === 'week') {
    start = t - ((d.getUTCDay() + 6) % 7) * DAY
    end = start + 6 * DAY
  }
  if (step === 'month') {
    start = Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), 1)
    end = Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + 1, 1) - DAY
  }
  return [toDate(Math.max(start, toTime(s.min))), toDate(Math.min(end, toTime(s.max)))]
}
// Столбик группы стоит на её середине (день — на самом дне): под тем участком цены, к которому относится.
function groupMid([first, last]: [string, string]): string {
  return toDate(toTime(first) + Math.floor((toTime(last) - toTime(first)) / DAY / 2) * DAY)
}

const monthName = new Intl.DateTimeFormat('ru-RU', {month: 'long', year: 'numeric', timeZone: 'UTC'})
function groupName(step: Step, [first, last]: [string, string]): string {
  if (step === 'week') return `Неделя ${day(first)} – ${day(last)}`
  const m = monthName.format(new Date(`${first}T00:00:00Z`)).replace(' г.', '')
  return m.charAt(0).toUpperCase() + m.slice(1)
}

// Сделки по группам: покупки и продажи складываются отдельно, по модулю суммы в рублях (с НКД). Ключ — день столбика.
type Group = {range: [string, string]; buy: number; sell: number; trades: AssetOperation[]}
export function tradeGroups(a: Asset | null, step: Step): Map<string, Group> {
  const result = new Map<string, Group>()
  const s = span(a)
  if (!s) return result
  for (const o of a?.operations ?? []) {
    if (o.kind !== 'buy' && o.kind !== 'sell') continue
    const range = groupRange(o.date, step, s)
    const key = groupMid(range)
    const g = result.get(key) ?? {range, buy: 0, sell: 0, trades: []}
    g[o.kind] += Math.abs(Number(o.amount))
    g.trades.unshift(o)
    result.set(key, g)
  }
  return result
}

const TIP_TRADES = 8

// Цена и дорожка сделок на одной оси дат за весь период; width — ширина графика в пикселях.
export function priceOption(a: Asset | null, width: number, theme: Theme) {
  const s = span(a)
  const step = stepOf(a, width)
  const groups = tradeGroups(a, step)
  const prices = a?.prices ?? []
  const priceByDate = new Map(prices.map(p => [p.date, Number(p.value)]))
  // Бумага была на конец дня — стоимость не 0. Отрезок цены к дню яркий, если бумага была в этот день или накануне.
  const owned = new Set((a?.values ?? []).filter(p => Number(p.value) !== 0).map(p => p.date))
  const held = (date: string) => owned.has(date) || owned.has(toDate(toTime(date) - DAY))

  // Подсказка общая для цены и дорожки: день, цена, сделки дня или его группы (сначала ранние).
  function tip(params: TooltipParam[]): string {
    const date = params[0]?.value[0]
    if (!date || !s) return ''
    const lines = [tipDay(date)]
    const price = priceByDate.get(date)
    if (price !== undefined) lines.push(`${swatch(theme.me)}Цена: <b>${money(price)} ₽</b>`)
    const g = groups.get(groupMid(groupRange(date, step, s)))
    if (g) {
      if (step !== 'day') lines.push(`<span style="color:${theme.muted}">${groupName(step, g.range)}</span>`)
      for (const o of g.trades.slice(0, TIP_TRADES)) {
        const when = step === 'day' ? '' : `${day(o.date)} · `
        lines.push(`${swatch(o.kind === 'buy' ? theme.bench : theme.fg)}${when}${kindName(o.kind)} · ${count(o.quantity)} шт. · <b>${signedRub(o.amount)} ₽</b>`)
      }
      if (g.trades.length > TIP_TRADES) lines.push(`<span style="color:${theme.muted}">и ещё ${g.trades.length - TIP_TRADES}</span>`)
    }
    return lines.join('<br>')
  }

  const bars = [...groups.entries()]
  const top = Math.max(1, ...bars.map(([, g]) => Math.max(g.buy, g.sell)))
  const stepPx = perDay(a, width) * {day: 1, week: 7, month: 30}[step]
  const barWidth = Math.max(1, Math.min(8, stepPx * 0.6))
  const bar = (name: string, color: string, data: [string, number][]) => ({
    name, type: 'bar', xAxisIndex: 1, yAxisIndex: 1, color, barWidth, barGap: '-100%', data,
  })
  return {
    animation: false,
    textStyle: {fontFamily: font},
    grid: [
      {...plot, top: PRICE_TOP, height: PRICE_HEIGHT},
      {...plot, top: TRACK_TOP, height: TRACK_HEIGHT},
    ],
    xAxis: [{...timeAxis(theme, false, s), gridIndex: 0}, {...timeAxis(theme, true, s), gridIndex: 1, axisLine: {show: false}}],
    yAxis: [{...valueAxis(theme, prices.map(p => Number(p.value)), 3), gridIndex: 0}, {type: 'value', gridIndex: 1, min: -top, max: top, show: false}],
    axisPointer: {link: [{xAxisIndex: 'all'}]},
    tooltip: {...tooltipStyle(theme), formatter: tip},
    series: [
      {name: 'Цена', type: 'line', showSymbol: false, color: theme.me, lineStyle: {width: 2, opacity: 0.3}, data: prices.map(p => [p.date, Number(p.value)])},
      {
        name: 'Цена, бумага у вас',
        type: 'line',
        showSymbol: false,
        color: theme.me,
        lineStyle: {width: 2},
        data: prices.map(p => [p.date, held(p.date) ? Number(p.value) : null]),
      },
      {
        ...bar('Покупки', theme.bench, bars.filter(([, g]) => g.buy > 0).map(([d, g]) => [d, g.buy])),
        markLine: {silent: true, symbol: 'none', label: {show: false}, lineStyle: {color: theme.line, type: 'solid', width: 1}, data: [{yAxis: 0}]},
      },
      bar('Продажи', theme.fg, bars.filter(([, g]) => g.sell > 0).map(([d, g]) => [d, -g.sell])),
    ],
  }
}
