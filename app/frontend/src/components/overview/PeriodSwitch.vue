<script setup lang="ts">
import {periodLabel, periods} from '../../periods'
import {vTip} from '../../tip'

// Выбранный период живёт в шапке: v-model с кодом периода для сервиса.
// short — короткие подписи («Всё» вместо «Всё время»), для узкой панели; asOf — день оценки из Overview.AsOf:
// из него номер года на кнопке «С начала года» (с подсказкой), в шапке и в панелях.
defineProps<{short?: boolean; asOf?: string}>()
const selected = defineModel<string>({required: true})
</script>

<template>
  <div class="seg periods" :class="{short}" role="group" aria-label="Период">
    <button
      v-for="p in periods"
      :key="p.code"
      type="button"
      :aria-pressed="p.code === selected"
      v-tip="p.tip"
      @click="selected = p.code"
    >
      {{ periodLabel(p, short, asOf) }}
    </button>
  </div>
</template>

<style scoped>
.periods button {
  height: 36px;
  min-width: 42px;
  padding: 0 10px;
  font-size: 14px;
  font-family: var(--cond);
  font-weight: 600;
}
/* В панели восемь кнопок помещаются в одну строку при ширине карточки бумаги 480px. */
.periods.short button {
  min-width: 36px;
  padding: 0 8px;
}
</style>
