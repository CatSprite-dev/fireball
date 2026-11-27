import {ref} from 'vue'
import {Events} from '@wailsio/runtime'

// Go собирает снимок данных в фоне и после каждого нового снимка шлёт событие data:updated
// (ui.EventDataUpdated). dataVersion растёт на каждое событие: компоненты держат его
// в источниках watch и по нему повторяют свои запросы.
export const dataVersion = ref(0)
Events.On('data:updated', () => {
  dataVersion.value++
})

// Снимка ещё нет (ui.ErrNotReady): это не ошибка, окно показывает «Загружаю…» до события.
export function notReady(e: unknown): boolean {
  return e instanceof Error && e.message === 'data not ready'
}

// Текст ошибки для окна; «снимка ещё нет» — пустая строка.
export function errorText(e: unknown): string {
  if (notReady(e)) return ''
  return e instanceof Error ? e.message : String(e)
}
