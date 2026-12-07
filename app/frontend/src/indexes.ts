// Индексы для сравнения и как их называть в окне. code — тикер индекса у брокера (load.IndexTickers).
export type IndexInfo = {
  code: string
  button: string // кнопка выбора и легенда графика
  label: string // строка панели
  of: string // «Рост …»
  in: string // «Призрак …», «как если бы деньги шли …»
  title: string // подсказка на кнопке
  note: string // сноска под карточками
}

export const indexes: IndexInfo[] = [
  {
    code: 'MCFTR',
    button: 'MCFTR',
    label: 'Индекс MCFTR',
    of: 'индекса MCFTR',
    in: 'в MCFTR',
    title: 'Индекс МосБиржи полной доходности брутто',
    note: 'Индекс полной доходности брутто: без налогов, обычно на ~1 п.п. в год выше реально достижимого.',
  },
  {
    code: 'RUSFARIND',
    button: 'Денежный рынок',
    label: 'Денежный рынок',
    of: 'денежного рынка',
    in: 'в денежном рынке',
    title: 'Индекс накопленной доходности RUSFAR (RUSFARIND), МосБиржа',
    note: 'Ставка денежного рынка RUSFAR, реинвестируемая каждый день. Без комиссий: фонды денежного рынка обычно отстают на 0,3–0,5 п.п. в год.',
  },
]

// indexInfo — подписи индекса по коду; неизвестный — по коду как есть.
export function indexInfo(code: string): IndexInfo {
  return indexes.find(i => i.code === code) ?? {code, button: code, label: code, of: code, in: `в ${code}`, title: code, note: ''}
}
