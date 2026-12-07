// Строка целей в окне. id — только для окна: у строки, где бумага ещё не выбрана, нет uid.
export type TargetRow = {
  id: number
  key: string
  uid: string
  ticker: string
  name: string
  logo: string
  color: string
  currency: string
  weight: string // как ввёл человек
}

let next = 0
export function rowID(): number {
  return ++next
}
