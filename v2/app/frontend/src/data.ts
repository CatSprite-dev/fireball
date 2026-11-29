import {ref} from 'vue'
import {Events} from '@wailsio/runtime'
import {PortfolioService} from '../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'

// Go собирает данные в фоне и после каждого нового набора шлёт событие data:updated
// (ui.EventDataUpdated). dataVersion растёт на каждое событие: компоненты держат его
// в источниках watch и по нему повторяют свои запросы. 0 — данных ещё нет: методы данных
// не вызываются, окно показывает «Загружаю…».
export const dataVersion = ref(0)

// Подключён ли брокер: false — окно показывает ввод токена; null — пока не знаем.
export const connected = ref<boolean | null>(null)

// Сначала подписка, потом вопросы «брокер подключён?» и «данные уже есть?»: иначе событие
// могло бы прийти между вопросом и подпиской и потеряться.
Events.On('data:updated', () => {
  dataVersion.value++
})
PortfolioService.Connected()
  .then(c => {
    if (connected.value === null) connected.value = c
  })
  .catch(() => {
    // Не узнали — считаем подключённым: экран токена не должен закрывать данные по ошибке.
    if (connected.value === null) connected.value = true
  })
PortfolioService.Ready()
  .then(ready => {
    if (ready && dataVersion.value === 0) dataVersion.value++
  })
  .catch(() => {
    // Не узнали — ждём события.
  })

// Текст ошибки для окна.
export function errorText(e: unknown): string {
  return e instanceof Error ? e.message : String(e)
}
