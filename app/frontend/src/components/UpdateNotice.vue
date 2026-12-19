<script setup lang="ts">
import {computed, nextTick, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {Events} from '@wailsio/runtime'
import {UpdateService} from '../../bindings/github.com/CatSprite-dev/fireball/v2/internal/update'
import {createUpdateFlow} from '../updateFlow'

const emit = defineEmits<{busy: [busy: boolean]}>()
const props = defineProps<{blocked: boolean; masked: boolean}>()
const {state, check, accept, dismiss, progress} = createUpdateFlow({
  check: UpdateService.Check,
  install: UpdateService.Install,
})

const checkingManually = ref(false)
function checkManually() {
  checkingManually.value = true
  return check()
}
function beginInstall() {
  if (!props.blocked && !props.masked) void accept()
}
defineExpose({check: checkManually})

let stopProgress: (() => void) | undefined
onMounted(() => {
  stopProgress = Events.On('fireball:update:progress', event => progress(event.data))
  void check(false)
})
onBeforeUnmount(() => stopProgress?.())

const modalHeading = ref<HTMLElement | null>(null)
const noticeHeading = ref<HTMLElement | null>(null)
const working = computed(() => state.value.kind === 'working')
watch(working, async busy => {
  emit('busy', busy)
  await nextTick()
  if (busy) modalHeading.value?.focus()
  else noticeHeading.value?.focus()
})

const stageLabel = {
  download: 'Скачиваю обновление…',
  verify: 'Проверяю подлинность обновления…',
  restart: 'Перезапускаю Fireball…',
}
</script>

<template>
  <div v-if="state.kind === 'working'" class="overlay">
    <section class="card modal" role="dialog" aria-modal="true" aria-labelledby="update-heading" @keydown.tab.prevent>
      <h2 id="update-heading" ref="modalHeading" tabindex="-1">Обновление Fireball {{ state.version }}</h2>
      <p role="status">{{ stageLabel[state.stage] }}</p>
      <template v-if="state.stage === 'download'">
        <progress v-if="state.percent !== null" aria-label="Скачивание обновления" :value="state.percent" max="100"></progress>
        <progress v-else aria-label="Скачивание обновления"></progress>
      </template>
      <p class="muted">Не закрывайте приложение до перезапуска.</p>
    </section>
  </div>
  <aside v-else-if="!masked && state.kind !== 'idle' && (state.kind !== 'checking' || checkingManually)"
    class="card notice" aria-labelledby="update-heading">
    <h2 id="update-heading" ref="noticeHeading" tabindex="-1">
      {{ state.kind === 'offer' ? 'Доступно обновление Fireball' : 'Обновление Fireball' }}
    </h2>
    <template v-if="state.kind === 'offer'">
      <p role="status">Версия {{ state.version }}. Fireball скачает и проверит обновление, затем перезапустится.</p>
      <p v-if="blocked" class="muted">Дождитесь окончания работы с данными.</p>
      <div class="actions">
        <button type="button" class="strong" :disabled="blocked" @click="beginInstall">Обновить и перезапустить</button>
        <button type="button" @click="dismiss">Не сейчас</button>
      </div>
    </template>
    <template v-else-if="state.kind === 'error'">
      <p role="alert">{{ state.message }}</p>
      <div class="actions">
        <button type="button" @click="checkManually">Проверить заново</button>
        <button type="button" @click="dismiss">Закрыть</button>
      </div>
    </template>
    <template v-else-if="state.kind === 'current'">
      <p role="status">Нет доступных обновлений.</p>
      <button type="button" @click="dismiss">Закрыть</button>
    </template>
    <p v-else class="muted" role="status">Проверяю обновления…</p>
  </aside>
</template>

<style scoped>
.card {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
  width: min(390px, calc(100vw - 32px));
  padding: 16px;
  border: 1px solid var(--line);
  background: var(--panel);
  box-shadow: 0 10px 24px rgba(0, 0, 0, .35);
  --wails-draggable: no-drag;
}
.notice {
  position: fixed;
  right: 16px;
  bottom: 16px;
  z-index: 93;
}
.overlay {
  position: fixed;
  inset: 0;
  z-index: 110;
  display: grid;
  place-items: center;
  background: rgba(0, 0, 0, .45);
  --wails-draggable: no-drag;
}
h2 {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
}
p {
  margin: 0;
}
.actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
button {
  min-height: 32px;
  padding: 0 10px;
  border: 1px solid var(--line);
  background: transparent;
  cursor: pointer;
}
button.strong {
  border-color: var(--fg);
  background: var(--fg);
  color: var(--inv);
  font-weight: 600;
}
button:disabled {
  opacity: .5;
  cursor: default;
}
progress {
  width: 100%;
  height: 8px;
  accent-color: var(--fg);
}
</style>
