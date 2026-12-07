<script setup lang="ts">
import {periods} from '../../periods'

// Выбранный период живёт в шапке: v-model с кодом периода для сервиса.
// short — короткие подписи («Всё» вместо «Всё время»), для узкой панели.
defineProps<{short?: boolean}>()
const selected = defineModel<string>({required: true})
</script>

<template>
  <div class="seg periods" role="group" aria-label="Период">
    <button
      v-for="p in periods"
      :key="p.code"
      type="button"
      :aria-pressed="p.code === selected"
      @click="selected = p.code"
    >
      {{ short ? p.short : p.button }}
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
</style>
