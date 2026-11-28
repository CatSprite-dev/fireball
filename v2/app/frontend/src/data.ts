import {ref} from 'vue'
import {Events} from '@wailsio/runtime'
import {PortfolioService} from '../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'

// Go собирает снимок данных в фоне и после каждого нового снимка шлёт событие data:updated
// (ui.EventDataUpdated). dataVersion растёт на каждое событие: компоненты держат его
// в источниках watch и по нему повторяют свои запросы. 0 — снимка ещё нет: методы данных
// не вызываются, окно показывает «Загружаю…».
export const dataVersion = ref(0)

// Сначала подписка, потом вопрос «снимок уже есть?»: иначе событие могло бы прийти
// между вопросом и подпиской и потеряться.
Events.On('data:updated', () => {
  dataVersion.value++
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
