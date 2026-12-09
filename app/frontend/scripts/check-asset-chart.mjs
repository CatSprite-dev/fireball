// Проверка графиков карточки бумаги без окна: настройки строит src/components/overview/assetChart.ts
// (через vite, как в сборке), ECharts рисует их в node (SSR), и проверка сравнивает пиксели:
// ось цены, дорожка сделок и ось стоимости покрывают весь период одинаково, столбик стоит под своим днём.
// Запуск: npm run check (из app/frontend). Ошибка — код выхода 1 и что разошлось.
import * as echarts from 'echarts'
import {runnerImport} from 'vite'

const {module: chart} = await runnerImport('/src/components/overview/assetChart.ts')
const theme = {fg: '#fff', muted: '#888', dim: '#333', line: '#444', panel: '#111', me: '#f80', bench: '#5af'}
const WIDTH = 420
let failed = 0
const near = (a, b) => Math.abs(a - b) < 0.6
function expect(ok, what) {
  if (!ok) {
    failed++
    console.error(`FAIL ${what}`)
  }
}
function days(from, to) {
  const result = []
  for (let t = Date.parse(`${from}T00:00:00Z`); t <= Date.parse(`${to}T00:00:00Z`); t += 86_400_000) result.push(new Date(t).toISOString().slice(0, 10))
  return result
}
function render(option) {
  const c = echarts.init(null, null, {renderer: 'svg', ssr: true, width: WIDTH, height: chart.PRICE_CHART_HEIGHT})
  c.setOption(option)
  return c
}
// Ось цены, ось дорожки и ось стоимости: края периода на краях области графика, любой день — в одном пикселе.
function checkAxes(name, asset, width) {
  const price = render(chart.priceOption(asset, width, theme))
  const value = render(chart.valueOption(asset, theme))
  const {min, max} = chart.span(asset)
  const left = chart.PLOT_LEFT
  const right = WIDTH - chart.PLOT_RIGHT
  for (const d of [min, ...asset.prices.map(p => p.date), max]) {
    const x0 = price.convertToPixel({xAxisIndex: 0}, d)
    const x1 = price.convertToPixel({xAxisIndex: 1}, d)
    const xv = value.convertToPixel({xAxisIndex: 0}, d)
    expect(near(x0, x1), `${name}: ${d} цена ${x0}, дорожка ${x1}`)
    expect(near(x0, xv), `${name}: ${d} цена ${x0}, стоимость ${xv}`)
  }
  expect(near(price.convertToPixel({xAxisIndex: 0}, min), left) && near(price.convertToPixel({xAxisIndex: 0}, max), right), `${name}: ось цены не на весь период`)
  expect(near(price.convertToPixel({xAxisIndex: 1}, min), left) && near(price.convertToPixel({xAxisIndex: 1}, max), right), `${name}: дорожка не на весь период`)
  expect(near(value.convertToPixel({xAxisIndex: 0}, min), left) && near(value.convertToPixel({xAxisIndex: 0}, max), right), `${name}: ось стоимости не на весь период`)
  // Столбики: середина нарисованного столбика — над днём своей группы на оси цены.
  const groups = chart.tradeGroups(asset, chart.stepOf(asset, width))
  for (const index of [2, 3]) {
    const data = price.getModel().getSeriesByIndex(index).getData()
    for (let i = 0; i < data.count(); i++) {
      const layout = data.getItemLayout(i)
      const date = data.getName(i) || [...groups.keys()].filter(k => (index === 2 ? groups.get(k).buy : groups.get(k).sell) > 0)[i]
      const x = price.convertToPixel({xAxisIndex: 0}, date)
      expect(near(layout.x + layout.width / 2, x), `${name}: столбик ${date} в ${layout.x + layout.width / 2}, день на оси цены ${x}`)
    }
  }
  // Подписи оси Y у цены и стоимости: соседние различаются.
  for (const [what, c] of [['цена', price], ['стоимость', value]]) {
    const axis = c.getModel().getComponent('yAxis', 0)
    const formatter = axis.get(['axisLabel', 'formatter'])
    const labels = axis.axis.scale.getTicks().map(t => formatter(t.value))
    expect(labels.length >= 2 && new Set(labels).size === labels.length, `${name}: подписи оси Y (${what}) совпадают: ${labels.join(' | ')}`)
    if (process.env.VERBOSE) console.log(`${name}, ${what}: ${labels.join(' | ')}`)
  }
  price.dispose()
  value.dispose()
}

// Облигация РЖД БО 001P-54R с живого счёта, период 1М на 09.12.2026: бумага торгуется с 01.12, куплена 08.12
// (150 шт., 151 557,00 ₽ с НКД). Цена начинается позже периода, ось — всё равно на весь период.
const bondValues = days('2026-11-08', '2026-12-09').map(d => ({date: d, value: d === '2026-12-08' ? '151542.00' : d === '2026-12-09' ? '151698.00' : '0.00'}))
const bondPrices = [
  ['2026-12-01', '999.90'], ['2026-12-02', '999.50'], ['2026-12-03', '1000.00'], ['2026-12-04', '999.80'], ['2026-12-05', '999.80'],
  ['2026-12-06', '999.80'], ['2026-12-07', '999.60'], ['2026-12-08', '999.40'], ['2026-12-09', '1000.00'],
].map(([date, value]) => ({date, value}))
const bond = {
  prices: bondPrices,
  values: bondValues,
  operations: [
    {date: '2026-12-08', kind: 'fee', account: 'Брокерский счёт', quantity: '', price: '', nkd: '', amount: '-449.78'},
    {date: '2026-12-08', kind: 'buy', account: 'Брокерский счёт', quantity: '150', price: '999.50', nkd: '1632.00', amount: '-151557.00'},
  ],
}
checkAxes('облигация, 1М', bond, WIDTH)

// Пять лет сделок раз в две недели: на день меньше 2px, сделки складываются по неделям или месяцам.
const longDays = days('2021-12-08', '2026-12-09')
const long = {
  prices: longDays.map((d, i) => ({date: d, value: String(100 + (i % 50))})),
  values: longDays.map(d => ({date: d, value: '1000.00'})),
  operations: longDays.filter((_, i) => i % 14 === 3).reverse().map((d, i) => ({
    date: d, kind: i % 3 ? 'buy' : 'sell', account: 'Счёт', quantity: '1', price: '100', nkd: '', amount: i % 3 ? '-100.00' : '100.00',
  })),
}
expect(chart.stepOf(long, WIDTH) !== 'day', `5 лет: шаг ${chart.stepOf(long, WIDTH)}, ждали неделю или месяц`)
checkAxes('5 лет', long, WIDTH)

// Подписи оси Y без окна: шаг от размаха, сокращение — только без потери знаков.
for (const [values, parts, want] of [
  [[999.4, 1000], 3, ['999,4', '999,6', '999,8', '1 000,0']],
  [[1013, 1022], 3, ['1 010', '1 015', '1 020', '1 025']],
  [[0, 151698], 4, ['0', '50 тыс.', '100 тыс.', '150 тыс.', '200 тыс.']],
  [[151500, 151700], 4, ['151,50 тыс.', '151,55 тыс.', '151,60 тыс.', '151,65 тыс.', '151,70 тыс.']],
  [[12_345_000, 12_345_900], 4, ['12 345,0 тыс.', '12 345,5 тыс.', '12 346,0 тыс.']],
]) {
  const y = chart.yScale(values, parts)
  const got = []
  // Разряды Intl разделяет неразрывным пробелом: для сравнения — обычный.
  for (let v = y.min; v <= y.max + y.interval / 2; v += y.interval) got.push(y.formatter(Number(v.toFixed(10))).replace(/\s/g, ' '))
  expect(JSON.stringify(got) === JSON.stringify(want), `подписи ${values}: ${got.join(' | ')}, ждали ${want.join(' | ')}`)
}

if (failed) {
  console.error(`check-asset-chart: ${failed} расхождений`)
  process.exit(1)
}
console.log('check-asset-chart: ok')
process.exit(0)
