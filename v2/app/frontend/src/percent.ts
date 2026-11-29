// Доли целей Пропорций: проценты строкой, как ввёл человек, «33,33» или «33.33».
// Складываются точно, по цифрам (BigInt), а не через float: 33,33 + 33,33 + 33,34 — ровно 100.

// Доля для Go: без пробелов, с точкой. Пусто — долю ещё не ввели.
export function normalizePercent(s: string): string {
  return s.trim().replace(',', '.')
}

// Можно ли сохранить долю: пусто или число от 0 до 100.
export function validPercent(s: string): boolean {
  const n = normalizePercent(s)
  if (n === '') return true
  if (!/^(\d+(\.\d*)?|\.\d+)$/.test(n)) return false
  return compare(n, '100') <= 0
}

// Сумма долей и сколько до 100: rest — модуль разницы, sign — 1 (не хватает), 0 (ровно), −1 (лишние).
// Неверные и пустые доли не считаются.
export function percentTotal(list: string[]): {total: string; rest: string; sign: number} {
  const parts = list.map(normalizePercent).filter(s => s !== '' && validPercent(s))
  const scale = Math.max(0, ...parts.map(fraction))
  const total = parts.reduce((sum, s) => sum + units(s, scale), 0n)
  const diff = units('100', scale) - total
  return {total: show(total, scale), rest: show(diff < 0n ? -diff : diff, scale), sign: diff > 0n ? 1 : diff < 0n ? -1 : 0}
}

function compare(a: string, b: string): number {
  const scale = Math.max(fraction(a), fraction(b))
  const d = units(a, scale) - units(b, scale)
  return d > 0n ? 1 : d < 0n ? -1 : 0
}

function fraction(s: string): number {
  const i = s.indexOf('.')
  return i < 0 ? 0 : s.length - i - 1
}

// «33.3» при scale 2 → 3330n.
function units(s: string, scale: number): bigint {
  const [int, frac = ''] = s.split('.')
  return BigInt((int || '0') + frac.padEnd(scale, '0'))
}

// 9500n при scale 2 → «95»; 3333n → «33,33».
function show(value: bigint, scale: number): string {
  const digits = value.toString().padStart(scale + 1, '0')
  const int = digits.slice(0, digits.length - scale)
  const frac = digits.slice(digits.length - scale).replace(/0+$/, '')
  return frac ? `${int},${frac}` : int
}

// Доля для показа: «33,33».
export function showPercent(s: string): string {
  return normalizePercent(s).replace('.', ',')
}
