// Периоды «Обзора». code — код периода для сервиса (разбирает periodStart в Go); button — кнопка в шапке,
// short — кнопка в панелях «Другие показатели» и карточки бумаги; tip — подсказка к кнопке;
// year — на обеих кнопках вместо button и short номер года из дня оценки Go (Overview.AsOf: от этого дня
// Go считает начало «С начала года»), пока его нет — button и short; name — строка периода под шапкой.
export type PeriodInfo = {code: string; button: string; short: string; tip?: string; year?: boolean; name: string}

export const periods: PeriodInfo[] = [
  {code: '7d', button: '7Д', short: '7Д', name: '7 дней'},
  {code: '1m', button: '1М', short: '1М', name: '1 месяц'},
  {code: '3m', button: '3М', short: '3М', name: '3 месяца'},
  {code: '6m', button: '6М', short: '6М', name: '6 месяцев'},
  {code: 'ytd', button: 'С начала года', short: 'Год', tip: 'С начала года.', year: true, name: 'С начала года'},
  {code: '12m', button: '12М', short: '12М', name: '12 месяцев'},
  {code: '5y', button: '5 лет', short: '5 лет', name: '5 лет'},
  {code: 'all', button: 'Всё время', short: 'Всё', name: 'Всё время'},
]

// periodLabel — подпись кнопки, short — короткой; asOf — день оценки "2026-12-09" или пусто.
export function periodLabel(p: PeriodInfo, short: boolean, asOf?: string): string {
  if (p.year && asOf) return asOf.slice(0, 4)
  return short ? p.short : p.button
}

// periodName — название периода по коду; неизвестный — код как есть.
export function periodName(code: string): string {
  return periods.find(p => p.code === code)?.name ?? code
}
