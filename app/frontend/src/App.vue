<script setup lang="ts">
import {computed, nextTick, onBeforeUnmount, ref, watch} from 'vue'
import OverviewPage from './components/overview/OverviewPage.vue'
import ProportionsPage from './components/proportions/ProportionsPage.vue'
import AccountsFilter from './components/overview/AccountsFilter.vue'
import PeriodSwitch from './components/overview/PeriodSwitch.vue'
import TokenScreen from './components/TokenScreen.vue'
import SettingsPanel from './components/SettingsPanel.vue'
import ResyncScreen from './components/ResyncScreen.vue'
import FirstLoadScreen from './components/FirstLoadScreen.vue'
import UnsupportedScreen from './components/UnsupportedScreen.vue'
import UpdateNotice from './components/UpdateNotice.vue'
import {PortfolioService} from '../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import {dateOf, dateTime, day} from './format'
import {connected, dataVersion, syncStatus} from './data'
import {certificateText, offlineText} from './sync'
import {vTip} from './tip'

const tabs = ['Обзор', 'Пропорции', 'Как считается'] as const
const tab = ref<(typeof tabs)[number]>('Обзор')

// Счета и период выбираются в шапке и действуют на весь «Обзор».
// null — счета ещё не загружены, выбора пока нет.
const accountIDs = ref<string[] | null>(null)
// Выбор счетов словами, как на кнопке «Счета»: для строки периода.
const accountsLabel = ref('')
const period = ref('12m')
// День, на который загружены данные: приходит с карточками «Обзора». Показывается, пока удачной
// синхронизации ещё не было; из него же номер года на кнопке периода «С начала года».
const asOf = ref('')

// Часы окна: «сегодня» в «Обновлено в …» пересчитывается сам, если окно открыто через полночь.
const now = ref(new Date())
const clock = setInterval(() => (now.value = new Date()), 30_000)

// «Обновлено только что» — первые 3 секунды после удачного обновления.
const justUpdated = ref(false)
let justTimer: ReturnType<typeof setTimeout> | undefined
watch(() => syncStatus.value?.running, (running, was) => {
  if (was && !running && syncStatus.value?.result === 'ok') {
    justUpdated.value = true
    clearTimeout(justTimer)
    justTimer = setTimeout(() => (justUpdated.value = false), 3000)
  }
})
onBeforeUnmount(() => {
  clearInterval(clock)
  clearTimeout(justTimer)
})

const hhmm = new Intl.DateTimeFormat('ru-RU', {hour: '2-digit', minute: '2-digit'})
const ddmm = new Intl.DateTimeFormat('ru-RU', {day: '2-digit', month: '2-digit'})
// Строка в шапке: идёт обновление, только что, время последнего удачного (сегодня без даты).
// short: та же строка, когда шапке не хватает места: «20:42» вместо «Обновлено в 20:42».
const updated = computed(() => {
  const st = syncStatus.value
  if (st?.running) return {full: 'Обновляю…', short: 'Обновляю…'}
  if (justUpdated.value) return {full: 'Обновлено только что', short: 'Только что'}
  if (st?.syncedAt) {
    const at = new Date(st.syncedAt)
    return at.toDateString() === now.value.toDateString()
      ? {full: `Обновлено в ${hhmm.format(at)}`, short: hhmm.format(at)}
      : {full: `Обновлено ${ddmm.format(at)} в ${hhmm.format(at)}`, short: `${ddmm.format(at)} ${hhmm.format(at)}`}
  }
  const text = asOf.value ? `Данные на ${day(asOf.value)}` : ''
  return {full: text, short: asOf.value ? day(asOf.value) : ''}
})

// Шапка всегда в одну строку. Если не помещается, сжимается по шагам: 1: «Обновлено в 20:42» до «20:42»,
// 2: ещё и короткие подписи периода («Всё» вместо «Всё время»), 3: ещё и без надписи FIREBALL OUTCOME
// (логотип остаётся). Шаг подбирается заново при смене ширины
// окна и содержимого шапки: от полного вида к сжатому, первый, при котором ничего не вылезает.
const header = ref<HTMLElement | null>(null)
const squeeze = ref(0)
let fitting = 0
async function fit() {
  const current = ++fitting
  for (let level = 0; level <= 3; level++) {
    squeeze.value = level
    await nextTick()
    const el = header.value
    if (current !== fitting || !el || el.scrollWidth <= el.clientWidth) return
  }
}
const updatedText = computed(() => (squeeze.value > 0 ? updated.value.short : updated.value.full))
const updatedTip = computed(() => {
  const st = syncStatus.value
  if (squeeze.value > 0 && updated.value.short !== updated.value.full) return updated.value.full + '.'
  return st?.syncedAt ? `Последнее обновление ${dateTime(st.syncedAt)}` : undefined
})
// Ширина окна: ResizeObserver на шапке (она появляется после экрана токена). Содержимое: строка
// «Обновлено», вкладка, подпись счетов (меняется и когда счета загрузились), год на кнопке периода.
const resize = new ResizeObserver(() => fit())
watch(header, (el, old) => {
  if (old) resize.unobserve(old)
  if (el) resize.observe(el)
})
watch(() => [updated.value.full, tab.value, accountsLabel.value, asOf.value], () => fit(), {flush: 'post'})
document.fonts?.ready.then(() => fit())
onBeforeUnmount(() => resize.disconnect())

// Смена токена из настроек или полосы «токен не принят»: тот же экран ввода, с «Отменой».
const changingToken = ref(false)
const settings = ref(false)
const updateNotice = ref<InstanceType<typeof UpdateNotice> | null>(null)
const updateInProgress = ref(false)
function checkUpdates() {
  settings.value = false
  void updateNotice.value?.check()
}
// Новый снимок может прийти ещё до завершения SetToken. Держим форму до ответа.
watch(() => syncStatus.value?.result, result => {
  if (result === 'accounts_changed') {
    connected.value = false
    dataVersion.value = 0
  }
}, {immediate: true})
const needsToken = computed(() => connected.value === false)
function changeToken() {
  settings.value = false
  changingToken.value = true
}
// «Скачать всё заново» подтверждено в настройках: заглушка на всё окно, остальное недоступно (inert).
const resyncing = ref(false)
function resync() {
  settings.value = false
  resyncing.value = true
}
// В базе есть операции, которые Fireball не умеет считать: данных нет, вместо окна их список.
const unsupported = computed(() => !resyncing.value && (syncStatus.value?.unsupported?.length ?? 0) > 0)
// Первая загрузка: данных ещё нет, а обновление идёт или не удалось — заглушка на всё окно.
const firstLoad = computed(() => {
  const st = syncStatus.value
  return dataVersion.value === 0 && !resyncing.value && !unsupported.value && !!st && (st.running || (st.result !== '' && st.result !== 'ok'))
})
// Пока на окне заглушка, остальное недоступно.
const covered = computed(() => settings.value || resyncing.value || firstLoad.value || unsupported.value)
async function tokenAccepted() {
  // После замены базы сборка нового снимка могла завершиться ошибкой.
  // Не затираем data:updated, пришедшее во время запроса Ready.
  const version = dataVersion.value
  const ready = await PortfolioService.Ready().catch(() => null)
  if (version === dataVersion.value && ready !== null) dataVersion.value = ready ? Math.max(version, 1) : 0
  accountIDs.value = null
  accountsLabel.value = ''
  asOf.value = ''
  connected.value = true
  changingToken.value = false
}

// ⟳ — обновить данные в фоне. Если обновление уже идёт, Go новое не запускает.
function refresh() {
  PortfolioService.Refresh().catch(() => {})
}
</script>

<template>
  <div :inert="updateInProgress">
  <!-- Брокер не подключён — вместо окна ввод токена. -->
  <TokenScreen v-if="needsToken || changingToken" :inert="settings" :cancelable="changingToken && !needsToken" @settings="settings = true" @connected="tokenAccepted" @cancel="changingToken = false" />
  <template v-else>
  <!-- Идёт синхронизация: тонкая полоса сверху на всю ширину, ничего не перекрывает и не сдвигает. -->
  <div v-if="syncStatus?.running" class="progress" aria-hidden="true"><span></span></div>
  <!-- Брокер не принял токен: данные из базы показываются как обычно, сверху — полоса. -->
  <div v-if="syncStatus?.result === 'unauthorized'" class="banner" role="alert" :inert="covered">
    <span>
      Токен больше не принимается брокером.
      <template v-if="syncStatus.syncedAt">Показаны данные от {{ dateOf(syncStatus.syncedAt) }}.</template>
    </span>
    <button type="button" @click="changeToken">Ввести новый токен</button>
  </div>
  <!-- Шапка — полоса под кнопками окна macOS: окно тянется за её фон, кнопки и списки таскать нельзя. -->
  <header ref="header" class="header" :class="{'no-name': squeeze >= 3}" :inert="covered">
    <div class="cell brand">
      <svg width="22" height="22" viewBox="0 0 24 24" aria-hidden="true">
        <circle cx="15" cy="12" r="6.5" fill="var(--me)" />
        <path d="M1.5 9h6M3.5 12h4M1.5 15h6" stroke="var(--me)" stroke-width="2.2" stroke-linecap="square" />
      </svg>
      <span class="name">FIREBALL OUTCOME</span>
    </div>

    <nav class="cell tabs" aria-label="Разделы">
      <button v-for="t in tabs" :key="t" type="button" :aria-pressed="t === tab" @click="tab = t">{{ t }}</button>
    </nav>

    <div class="cell spacer"></div>

    <!-- Счета и период — для «Обзора»: на других вкладках скрыты, но не уничтожаются, чтобы выбор сохранился. -->
    <div v-show="tab === 'Обзор'" class="cell control">
      <AccountsFilter @change="ids => (accountIDs = ids)" @label="text => (accountsLabel = text)" />
    </div>

    <div v-show="tab === 'Обзор'" class="cell control">
      <PeriodSwitch v-model="period" :asOf="asOf" :short="squeeze >= 2" />
    </div>

    <div class="cell control">
      <span class="as-of" v-tip="updatedTip">
        <span class="date" aria-live="polite">{{ updatedText }}</span>
        <span v-if="syncStatus?.result === 'offline'" class="offline muted" v-tip="`${offlineText} Показаны данные из базы.`">нет связи</span>
        <span v-else-if="syncStatus?.result === 'certificate'" class="offline muted" v-tip="`${certificateText} Показаны данные из базы.`">ошибка сертификата</span>
      </span>
      <button
        type="button"
        class="icon"
        :class="{spin: syncStatus?.running}"
        :aria-label="syncStatus?.running ? 'Данные обновляются' : 'Обновить данные'"
        v-tip="syncStatus?.running ? 'Данные обновляются' : 'Обновить данные'"
        :aria-busy="syncStatus?.running"
        :disabled="syncStatus?.running"
        @click="refresh"
      >
        <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true">
          <path d="M13.5 8a5.5 5.5 0 1 1-1.6-3.9M13.5 2.5v3h-3" fill="none" stroke="var(--fg)" stroke-width="1.6" stroke-linecap="square" />
        </svg>
      </button>
      <button type="button" class="icon" aria-label="Настройки" v-tip="'Настройки'" @click="settings = true">
        <!-- Шестерёнка: обод с восемью зубцами и отверстие посередине. -->
        <svg width="15" height="15" viewBox="0 0 16 16" aria-hidden="true">
          <path
            d="M13.03 6.03 L15.03 6.46 L15.03 9.54 L13.03 9.97 L12.95 10.16 L14.06 11.88 L11.88 14.06 L10.16 12.95 L9.97 13.03 L9.54 15.03 L6.46 15.03 L6.03 13.03 L5.84 12.95 L4.12 14.06 L1.94 11.88 L3.05 10.16 L2.97 9.97 L0.97 9.54 L0.97 6.46 L2.97 6.03 L3.05 5.84 L1.94 4.12 L4.12 1.94 L5.84 3.05 L6.03 2.97 L6.46 0.97 L9.54 0.97 L9.97 2.97 L10.16 3.05 L11.88 1.94 L14.06 4.12 L12.95 5.84 Z"
            fill="none"
            stroke="var(--fg)"
            stroke-width="1.3"
            stroke-linejoin="round"
          />
          <circle cx="8" cy="8" r="2.3" fill="none" stroke="var(--fg)" stroke-width="1.3" />
        </svg>
      </button>
    </div>
  </header>

  <main class="main" :inert="covered">
    <!-- KeepAlive: при уходе на другую вкладку «Обзор» и «Пропорции» не уничтожаются — режим графика,
         галочки, сортировка, счёт и введённые цели сохраняются, данные заново не запрашиваются. -->
    <KeepAlive>
      <OverviewPage v-if="tab === 'Обзор'" v-model:period="period" :accountIDs="accountIDs" :accountsLabel="accountsLabel" @as-of="d => (asOf = d)" />
      <ProportionsPage v-else-if="tab === 'Пропорции'" />
    </KeepAlive>
    <div v-if="tab === 'Как считается'" class="empty">Раздел «{{ tab }}» пока не готов.</div>
  </main>
  <ResyncScreen v-if="resyncing" @done="resyncing = false" />
  <FirstLoadScreen v-if="firstLoad" @change-token="changeToken" />
  <UnsupportedScreen v-if="unsupported" @settings="settings = true" />
  </template>
  <SettingsPanel v-if="settings" :removalOnly="needsToken" @close="settings = false" @change-token="changeToken" @resync="resync" @check-updates="checkUpdates" />
  </div>
  <UpdateNotice ref="updateNotice" :masked="settings" :blocked="resyncing || changingToken || !!syncStatus?.running" @busy="updateInProgress = $event" />
</template>

<style scoped>
/* Ячейки шапки разделены линией в 1px: фон шапки — цвет линии, у ячеек — фон блока. */
.header {
  display: flex;
  flex-wrap: nowrap;
  align-items: stretch;
  gap: 1px;
  background: var(--line);
  border-bottom: 1px solid var(--line);
  --wails-draggable: drag;
}
.cell {
  display: flex;
  flex-shrink: 0;
  align-items: center;
  min-height: 52px;
  background: var(--panel);
}
.cell button, .control {
  --wails-draggable: no-drag;
}
/* Слева место под кнопки окна macOS. */
.brand {
  gap: 10px;
  padding: 0 18px 0 84px;
}
.no-name .name {
  display: none;
}
.name {
  font-family: var(--cond);
  font-weight: 700;
  font-size: 19px;
  letter-spacing: .08em;
  white-space: nowrap;
}
.tabs button {
  height: 100%;
  white-space: nowrap;
  padding: 0 16px;
  border: 0;
  border-bottom: 2px solid transparent;
  background: transparent;
  color: var(--muted);
  font-size: 14px;
  font-weight: 600;
  cursor: pointer;
}
.tabs button[aria-pressed="true"] {
  border-bottom-color: var(--fg);
  color: var(--fg);
}
.spacer {
  flex: 1 1 0;
  min-width: 0;
}
.control {
  gap: 12px;
  padding: 8px 14px;
}
.as-of {
  display: flex;
  flex-direction: column;
  line-height: 1.15;
}
.date {
  font-family: var(--cond);
  font-size: 15px;
  font-weight: 600;
  white-space: nowrap;
}
.offline {
  font-size: 12px;
}
.icon:disabled {
  opacity: .5;
  cursor: default;
}
.progress {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  z-index: 100;
  height: 2px;
  overflow: hidden;
  pointer-events: none;
}
.progress span {
  position: absolute;
  top: 0;
  bottom: 0;
  width: 30%;
  background: var(--fg);
  animation: progress 1.2s ease-in-out infinite;
}
@keyframes progress {
  from {
    left: -30%;
  }
  to {
    left: 100%;
  }
}
.icon.spin svg {
  animation: spin 1s linear infinite;
}
@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}
.banner {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px 16px;
  padding: 10px 18px 10px 84px;
  border-bottom: 1px solid var(--neg);
  background: var(--panel);
  color: var(--fg);
  --wails-draggable: drag;
}
.banner button {
  height: 32px;
  padding: 0 12px;
  border: 1px solid var(--fg);
  background: var(--fg);
  color: var(--inv);
  font-weight: 600;
  cursor: pointer;
  --wails-draggable: no-drag;
}
.icon {
  width: 36px;
  height: 36px;
  display: flex;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--line);
  background: transparent;
  cursor: pointer;
}
.main {
  --wails-draggable: no-drag;
  padding: 14px;
}
.empty {
  border: 1px dashed var(--line);
  padding: 40px;
  text-align: center;
  color: var(--muted);
}
</style>
