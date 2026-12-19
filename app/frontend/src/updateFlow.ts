import {shallowRef} from 'vue'

type Stage = 'download' | 'verify' | 'restart'
type UpdateState =
  | {kind: 'idle' | 'checking' | 'current'}
  | {kind: 'offer'; version: string}
  | {kind: 'working'; version: string; stage: Stage; percent: number | null}
  | {kind: 'error'; message: string}

type Bridge = {
  check: () => Promise<{version: string} | null>
  install: (version: string) => Promise<void>
}

const errorCode = (error: unknown) => error instanceof Error ? error.message : error

function installError(error: unknown): string {
  switch (errorCode(error)) {
    case 'UPDATE_BUSY':
      return 'Дождитесь окончания работы с данными, затем проверьте обновления снова.'
    case 'UPDATE_CONFIRM_AGAIN':
      return 'Доступная версия изменилась. Проверьте обновления снова.'
    case 'UPDATE_RESTART_FAILED':
      return 'Не удалось подготовить перезапуск. Fireball продолжает работать; проверьте обновления снова.'
    default:
      return 'Не удалось скачать или проверить обновление. Fireball продолжает работать.'
  }
}

export function createUpdateFlow(bridge: Bridge) {
  const state = shallowRef<UpdateState>({kind: 'idle'})

  async function check(manual = true) {
    if (state.value.kind === 'checking' || state.value.kind === 'working') return
    state.value = {kind: 'checking'}
    try {
      const release = await bridge.check()
      state.value = release
        ? {kind: 'offer', version: release.version}
        : {kind: manual ? 'current' : 'idle'}
    } catch (error) {
      // Проблемы с сетью и неподдерживаемые сборки не прерывают запуск.
      const message = errorCode(error) === 'UPDATE_UNSUPPORTED'
        ? 'В этой сборке автообновление недоступно.'
        : 'Не удалось проверить наличие обновления. Попробуйте ещё раз позже.'
      state.value = manual ? {kind: 'error', message} : {kind: 'idle'}
    }
  }

  function dismiss() {
    if (state.value.kind === 'offer' || state.value.kind === 'current' || state.value.kind === 'error') {
      state.value = {kind: 'idle'}
    }
  }

  async function accept() {
    if (state.value.kind !== 'offer') return
    const {version} = state.value
    state.value = {kind: 'working', version, stage: 'download', percent: null}
    try {
      await bridge.install(version)
      state.value = {kind: 'working', version, stage: 'restart', percent: null}
    } catch (error) {
      // Сетевой ответ и локальные пути не показываем; повтор требует новой проверки и согласия.
      state.value = {kind: 'error', message: installError(error)}
    }
  }

  function progress(data: unknown) {
    const current = state.value
    if (current.kind !== 'working' || !data || typeof data !== 'object' || !('stage' in data)) return
    const {stage} = data
    if (stage !== 'download' && stage !== 'verify' && stage !== 'restart') return
    if (current.stage === 'restart' || (current.stage === 'verify' && stage === 'download')) return
    const percent = 'percent' in data && typeof data.percent === 'number' && Number.isFinite(data.percent) &&
      data.percent >= 0 ? Math.min(100, Math.round(data.percent)) : null
    state.value = {kind: 'working', version: current.version, stage, percent}
  }

  return {state, check, accept, dismiss, progress}
}
