// Показ денег и процентов. Числа приходят из Go строкой; в число — только для показа, считать с ним нельзя.

const money = new Intl.NumberFormat('ru-RU', {minimumFractionDigits: 2, maximumFractionDigits: 2})
const signed = new Intl.NumberFormat('ru-RU', {minimumFractionDigits: 2, maximumFractionDigits: 2, signDisplay: 'exceptZero'})

// Минус — типографский, как в макете.
function minus(s: string): string {
  return s.replace('-', '−')
}

// «1 044 651,48»; пустая строка — прочерк.
export function rub(s: string | undefined): string {
  return s ? minus(money.format(Number(s))) : '—'
}

// «+10 421,47» / «−2 231,90» / «0,00».
export function signedRub(s: string | undefined): string {
  return s ? minus(signed.format(Number(s))) : '—'
}

// «+15,50%»; unit — «%» или « п.п.».
export function signedPercent(s: string | undefined, unit = '%'): string {
  return s ? `${minus(signed.format(Number(s)))}${unit}` : `—${unit}`
}

// Класс цвета по знаку: pos, neg или muted.
export function tone(s: string | undefined): string {
  const n = Number(s)
  if (!s || n === 0) return 'muted'
  return n > 0 ? 'pos' : 'neg'
}

// «2026-11-21» → «21.11.2026».
export function day(s: string | undefined): string {
  if (!s) return '—'
  const [y, m, d] = s.split('-')
  return `${d}.${m}.${y}`
}

// Отрезок дат через короткое тире: «07.12.2025 – 07.12.2026».
export function range(from: string | undefined, to: string | undefined): string {
  return `${day(from)} – ${day(to)}`
}

// Время RFC 3339 → «30.11.2026 09:15» по часам компьютера.
const dateTimeFormat = new Intl.DateTimeFormat('ru-RU', {day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit'})
export function dateTime(s: string | undefined): string {
  return s ? dateTimeFormat.format(new Date(s)).replace(',', '') : '—'
}

// Время RFC 3339 → «30.11.2026» по часам компьютера.
export function dateOf(s: string | undefined): string {
  return s ? dateTime(s).split(' ')[0] : '—'
}
