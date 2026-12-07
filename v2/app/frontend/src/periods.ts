// Периоды «Обзора». code — код периода для сервиса; button — кнопка в шапке, short — кнопка в панели
// «Другие показатели»; name — строка периода под шапкой.
export type PeriodInfo = {code: string; button: string; short: string; name: string}

export const periods: PeriodInfo[] = [
  {code: '1m', button: '1М', short: '1М', name: '1 месяц'},
  {code: '3m', button: '3М', short: '3М', name: '3 месяца'},
  {code: '6m', button: '6М', short: '6М', name: '6 месяцев'},
  {code: '12m', button: '12М', short: '12М', name: '12 месяцев'},
  {code: '5y', button: '5 лет', short: '5 лет', name: '5 лет'},
  {code: 'all', button: 'Всё время', short: 'Всё', name: 'Всё время'},
]

// periodName — название периода по коду; неизвестный — код как есть.
export function periodName(code: string): string {
  return periods.find(p => p.code === code)?.name ?? code
}
