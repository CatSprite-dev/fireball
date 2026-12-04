import type {SyncStatus} from '../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'

// Подписи шагов обновления (load.Step* в Go). Незнакомый шаг — без подписи.
const stepLabels: Record<string, string> = {
  accounts: 'Счета',
  operations: 'Операции',
  portfolios: 'Портфели',
  instruments: 'Инструменты',
  exchange: 'Справочник биржи',
  bonds: 'Облигации',
  logos: 'Логотипы',
  candles: 'Свечи',
  accrued: 'Купоны',
  targets: 'Цели Пропорций',
  read: 'Собираю данные',
}

export function stepLabel(step: string | undefined): string {
  return (step && stepLabels[step]) || ''
}

// Почему синхронизация не удалась, для заглушек на всё окно. Подробности ошибки шага человеку
// не показываются: Go пишет их в лог.
export function syncFailure(st: SyncStatus): string {
  switch (st.result) {
    case 'offline':
      return 'Не удалось скачать: нет связи с брокером.'
    case 'unauthorized':
      return 'Не удалось скачать: брокер не принял токен.'
  }
  return 'Брокер ответил ошибкой, попробуйте позже.'
}
