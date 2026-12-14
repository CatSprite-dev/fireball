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

export const offlineText =
  'Не удаётся соединиться с сервером Т-Инвестиций. Если включён VPN, попробуйте его выключить или добавить tbank.ru в исключения.'
export const certificateText = 'Не удалось проверить сертификат сервера Т-Инвестиций.'

// Почему синхронизация не удалась, для заглушек на всё окно. Подробности ошибки шага человеку
// не показываются: Go пишет их в лог.
export function syncFailure(st: SyncStatus): string {
  switch (st.result) {
    case 'offline':
      return offlineText
    case 'certificate':
      return certificateText
    case 'unauthorized':
      return 'Не удалось скачать: брокер не принял токен.'
  }
  return 'Не удалось обновить данные портфеля. Попробуйте ещё раз'
}
