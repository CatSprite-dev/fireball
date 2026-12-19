<script setup lang="ts">
import {ref} from 'vue'
import {PortfolioService} from '../../bindings/github.com/CatSprite-dev/fireball/v2/internal/ui'
import {errorText, syncStatus} from '../data'

// Ввод токена брокера. Токен уходит в Go и обратно в окно не возвращается.
// cancelable — смена токена из настроек или полосы «токен не принят»: «Отмена» возвращает назад.
defineProps<{cancelable?: boolean}>()
const emit = defineEmits<{connected: []; cancel: []; settings: []}>()

const token = ref('')
const confirmation = ref('')
const busy = ref(false)
const error = ref('')

async function connect() {
  const value = token.value.trim()
  if (!value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    confirmation.value = await PortfolioService.SetToken(value, confirmation.value)
    if (confirmation.value) return
    token.value = ''
    emit('connected')
  } catch (e) {
    confirmation.value = ''
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="screen">
    <!-- Полоса под кнопками окна macOS: окно тянется за неё. -->
    <div class="drag">
      <svg width="22" height="22" viewBox="0 0 24 24" aria-hidden="true">
        <circle cx="15" cy="12" r="6.5" fill="var(--me)" />
        <path d="M1.5 9h6M3.5 12h4M1.5 15h6" stroke="var(--me)" stroke-width="2.2" stroke-linecap="square" />
      </svg>
      <span class="name">FIREBALL OUTCOME</span>
    </div>

    <form class="card" @submit.prevent="connect">
      <h1>Подключите Т-Инвестиции</h1>
      <p v-if="syncStatus?.result === 'accounts_changed'" class="muted">Часть сохранённых счетов недоступна. Введите токен заново, чтобы проверить состав счетов.</p>
      <p v-else class="muted">Fireball читает данные брокера по токену T-Invest API.</p>
      <p v-if="confirmation" role="alert">
        Доступен другой набор счетов. Fireball скачает данные заново и заменит прежнюю историю.
        Для счетов, которых больше нет в списке, будут удалены и цели «Пропорций».
        Если хотите сохранить прежние данные, не подтверждайте замену.
      </p>
      <ol v-else class="steps muted">
        <li>Откройте сайт Т-Инвестиций и войдите в аккаунт.</li>
        <li>
          Перейдите в «Настройки» и промотайте в самый низ, до блока «Токены T-Bank Invest API».
          Нажмите «Создать токен».
        </li>
        <li>
          В разделе «Токен T-Invest» выберите:
          <ul>
            <li>«Все счета», чтобы Fireball видел весь портфель;</li>
            <li>«Только просмотр».</li>
          </ul>
          Нажмите «Выпустить токен». Токен для песочницы не подойдёт.
        </li>
        <li>Скопируйте токен и вставьте сюда.</li>
      </ol>

      <label class="label" for="token">Токен</label>
      <input
        id="token"
        v-model="token"
        @input="confirmation = ''"
        type="password"
        autocomplete="off"
        spellcheck="false"
        :disabled="busy"
        :aria-invalid="error !== ''"
        aria-describedby="token-error"
      />
      <p id="token-error" class="error" role="alert">{{ error }}</p>

      <button type="submit" class="connect" :disabled="busy || !token.trim()">
        {{ confirmation ? (busy ? 'Скачиваю данные…' : 'Заменить данные и подключить') : (busy ? 'Проверяю…' : 'Подключить') }}
      </button>
      <button v-if="cancelable" type="button" class="cancel" :disabled="busy" @click="emit('cancel')">Отмена</button>

      <button v-else-if="confirmation" type="button" class="cancel" :disabled="busy" @click="confirmation = ''; token = ''">Отмена</button>
      <button v-else type="button" class="cancel" :disabled="busy" @click="emit('settings')">Удалить данные</button>

      <p class="note muted">
        С токеном «Только просмотр» нельзя покупать, продавать и выводить деньги.
        Он хранится в защищённом хранилище системы на этом компьютере и отправляется
        только в Т-Инвестиции.
      </p>
    </form>
  </div>
</template>

<style scoped>
.screen {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
}
.drag {
  display: flex;
  align-items: center;
  gap: 10px;
  min-height: 52px;
  padding: 0 18px 0 84px;
  border-bottom: 1px solid var(--line);
  background: var(--panel);
  --wails-draggable: drag;
}
.name {
  font-family: var(--cond);
  font-weight: 700;
  font-size: 19px;
  letter-spacing: .08em;
}
.card {
  --wails-draggable: no-drag;
  width: min(460px, calc(100% - 32px));
  margin: 64px auto;
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 24px;
  border: 1px solid var(--line);
  background: var(--panel);
  -webkit-user-select: text;
  user-select: text;
}
h1 {
  margin: 0 0 4px;
  font-size: 20px;
  font-weight: 600;
}
p {
  margin: 0;
  line-height: 1.5;
}
.steps {
  margin: 0;
  padding-left: 20px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  line-height: 1.5;
}
.steps ul {
  margin: 4px 0;
  padding-left: 18px;
  list-style: disc;
}
.note {
  margin-top: 6px;
  font-size: 12px;
}
.label {
  margin-top: 8px;
}
input {
  height: 40px;
  padding: 0 12px;
  border: 1px solid var(--line);
  border-radius: 0;
  background: var(--bg);
  color: var(--fg);
  font: inherit;
  font-size: 14px;
}
input:focus {
  outline: 1px solid var(--fg);
  outline-offset: -1px;
}
.error {
  min-height: 18px;
  color: var(--neg);
}
.connect {
  height: 40px;
  border: 1px solid var(--fg);
  border-radius: 0;
  background: var(--fg);
  color: var(--inv);
  font-weight: 600;
  cursor: pointer;
}
.connect:disabled {
  opacity: .5;
  cursor: default;
}
.cancel {
  height: 40px;
  border: 1px solid var(--line);
  border-radius: 0;
  background: transparent;
  cursor: pointer;
}
</style>
