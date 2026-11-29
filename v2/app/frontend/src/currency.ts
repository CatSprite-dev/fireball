// Знаки валют для кружков и значков; нет знака — код валюты.
const signs: Record<string, string> = {RUB: '₽', USD: '$', EUR: '€', CNY: '¥', JPY: '¥', HKD: 'HK$', GBP: '£', CHF: '₣', KZT: '₸', TRY: '₺'}

export function currencySign(code: string): string {
  return signs[code] ?? code
}

// «юани», «доллары»: за что покупается бумага в этой валюте.
const names: Record<string, string> = {USD: 'доллары', EUR: 'евро', CNY: 'юани', HKD: 'гонконгские доллары', GBP: 'фунты', CHF: 'франки', KZT: 'тенге', TRY: 'лиры', JPY: 'иены'}

// Подсказка у бумаги не за рубли: деньги в плане — рубли, а покупать её нужно за валюту.
export function currencyHint(code: string): string {
  const name = names[code]
  return name ? `Покупается за ${name}: нужны ${name} на счёте` : `Покупается за ${code}: нужна валюта ${code} на счёте`
}
