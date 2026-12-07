<script setup lang="ts">
import {nextTick, onBeforeUnmount, ref, watch} from 'vue'
import {PortfolioService} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import type {Found} from '../../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import SecurityAvatar from '../SecurityAvatar.vue'
import {currencySign} from '../../currency'
import {errorText} from '../../data'

// Поле поиска бумаги с выпадающим списком. Ищет Go (ui.Search) по справочнику биржи, без сети.
// taken — ключи бумаг, которые уже в других строках целей: их не выбрать, одна цель на бумагу.
const props = defineProps<{accountID: string; taken: string[]; autofocus?: boolean}>()
// cancel — ушли без выбора: бумага строки остаётся прежней.
const emit = defineEmits<{pick: [found: Found]; cancel: []}>()

const query = ref('')
const results = ref<Found[]>([])
const error = ref('')
const open = ref(false)
const active = ref(0)
const input = ref<HTMLInputElement | null>(null)

// Запрос — через 150 мс после последней буквы; ответы могут прийти не по порядку, берём последний.
let timer: ReturnType<typeof setTimeout> | undefined
let request = 0
watch(query, q => {
  clearTimeout(timer)
  const current = ++request
  if (q.trim() === '') {
    results.value = []
    open.value = false
    return
  }
  timer = setTimeout(async () => {
    try {
      const found = (await PortfolioService.Search(props.accountID, q)) ?? []
      if (current !== request) return
      results.value = found
      error.value = ''
      active.value = Math.max(0, found.findIndex(f => !props.taken.includes(f.key)))
      open.value = true
    } catch (e) {
      if (current === request) error.value = errorText(e)
    }
  }, 150)
})
onBeforeUnmount(() => clearTimeout(timer))

if (props.autofocus) nextTick(() => input.value?.focus())

function pick(f: Found) {
  if (props.taken.includes(f.key)) return
  open.value = false
  emit('pick', f)
}

function move(step: number) {
  if (!open.value || results.value.length === 0) return
  active.value = (active.value + step + results.value.length) % results.value.length
}

function enter() {
  const f = results.value[active.value]
  if (open.value && f) pick(f)
}

// Уйти без выбора — Esc или фокус ушёл: список закрывается, строка возвращается к выбранной бумаге
// (у новой строки без бумаги остаётся поле поиска). Бумага меняется только выбором из списка.
function leave() {
  open.value = false
  emit('cancel')
}

// Список живёт в <Teleport to="body"> с position: fixed: таблица Пропорций лежит в .scroll
// с overflow-x: auto, из-за него overflow-y тоже auto, и absolute-список обрезался по краю таблицы.
// Поэтому координаты считаем сами по полю ввода и пересчитываем на прокрутку и resize.
const popupStyle = ref<Record<string, string>>({})

function place() {
  const el = input.value
  if (!el) return
  const r = el.getBoundingClientRect()
  const below = window.innerHeight - r.bottom - 4
  const above = r.top - 4
  const up = below < 200 && above > below
  popupStyle.value = {
    left: `${r.left}px`,
    width: `${r.width}px`,
    ...(up ? {bottom: `${window.innerHeight - r.top + 4}px`} : {top: `${r.bottom + 4}px`}),
    maxHeight: `${Math.max(0, Math.min(360, up ? above : below))}px`,
  }
}

function unlisten() {
  window.removeEventListener('resize', place)
  window.removeEventListener('scroll', place, true)
}

watch(open, o => {
  if (!o) return unlisten()
  place()
  window.addEventListener('resize', place)
  window.addEventListener('scroll', place, true)
})
onBeforeUnmount(unlisten)
</script>

<template>
  <div class="picker">
    <input
      ref="input"
      v-model="query"
      type="text"
      class="field"
      placeholder="Тикер или название"
      aria-label="Поиск бумаги"
      autocomplete="off"
      spellcheck="false"
      @focus="open = results.length > 0"
      @blur="leave"
      @keydown.down.prevent="move(1)"
      @keydown.up.prevent="move(-1)"
      @keydown.enter.prevent="enter"
      @keydown.esc.prevent="leave"
    />
    <p v-if="error" class="hint error">{{ error }}</p>

    <!-- mousedown.prevent: поле не теряет фокус до клика, иначе список закрылся бы раньше выбора. -->
    <Teleport to="body">
      <ul v-if="open" class="popup" :style="popupStyle" role="listbox" @mousedown.prevent>
        <li v-if="results.length === 0" class="empty muted">Ничего не нашлось</li>
        <li
          v-for="(f, i) in results"
          :key="f.uid"
          role="option"
          :aria-selected="i === active"
          :aria-disabled="taken.includes(f.key)"
          :class="['item', {active: i === active, disabled: taken.includes(f.key)}]"
          @mouseenter="active = i"
          @click="pick(f)"
        >
          <SecurityAvatar :logo="f.logo" :name="f.name" :ticker="f.ticker" :color="f.color" />
          <span class="name">{{ f.name || f.ticker }}</span>
          <span class="ticker">{{ f.ticker }}</span>
          <span v-if="f.currency && f.currency !== 'RUB'" class="currency" :title="f.currency">{{ currencySign(f.currency) }}</span>
          <span class="marks">
            <span v-if="taken.includes(f.key)" class="mark">уже в целях</span>
            <span v-if="f.mine" class="mark mine">моя</span>
            <span v-if="f.forQual" class="mark">для квалов</span>
          </span>
        </li>
      </ul>
    </Teleport>
  </div>
</template>

<style scoped>
.picker {
  position: relative;
  min-width: 0;
}
.field {
  width: 100%;
  height: 36px;
  padding: 0 10px;
  border: 1px solid var(--line);
  border-radius: 0;
  background: transparent;
  color: var(--fg);
  font: inherit;
  font-size: 14px;
  outline: none;
  -webkit-user-select: text;
  user-select: text;
}
.field:focus {
  border-color: var(--fg);
}
.hint {
  margin: 4px 0 0;
  font-size: 12px;
}
.error {
  color: var(--neg);
}
.popup {
  position: fixed;
  z-index: 40;
  /* В body список не наследует шрифт ячейки таблицы: задаём тот же, что у td в ProportionsTable. */
  font-family: var(--cond);
  font-size: 15px;
  margin: 0;
  padding: 4px 0;
  overflow-y: auto;
  list-style: none;
  background: var(--panel);
  border: 1px solid var(--fg);
  box-shadow: 0 16px 40px rgba(0, 0, 0, .35);
}
.item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 7px 12px;
  cursor: pointer;
}
.item.active {
  background: var(--sub);
}
.item.disabled {
  opacity: 0.5;
  cursor: default;
}
.empty {
  padding: 7px 12px;
}
.name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-weight: 600;
}
.ticker {
  font-family: var(--cond);
  font-size: 12px;
  color: var(--muted);
  white-space: nowrap;
}
.currency {
  min-width: 22px;
  padding: 0 4px;
  border: 1px solid var(--line);
  font-family: var(--cond);
  font-size: 12px;
  text-align: center;
}
.marks {
  display: flex;
  gap: 6px;
  margin-left: auto;
}
.mark {
  padding: 1px 6px;
  border: 1px solid var(--line);
  color: var(--muted);
  font-family: var(--cond);
  font-size: 11px;
  font-weight: 600;
  letter-spacing: .06em;
  text-transform: uppercase;
  white-space: nowrap;
}
.mark.mine {
  border-color: var(--me);
  color: var(--me);
}
</style>
