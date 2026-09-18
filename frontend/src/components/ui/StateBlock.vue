<script setup lang="ts">
defineProps<{
  state: 'loading' | 'empty' | 'error'
  title: string
  detail?: string
}>()
</script>

<template>
  <div
    class="state-block"
    :class="`state-${state}`"
    :data-state="state"
  >
    <div
      v-if="state === 'loading'"
      class="state-block__spinner"
      aria-hidden="true"
    />
    <div
      v-else
      class="state-block__mark"
      aria-hidden="true"
    >
      {{ state === 'error' ? '!' : '·' }}
    </div>
    <strong class="state-block__title">
      {{ title }}
    </strong>
    <p
      v-if="detail"
      class="state-block__detail"
    >
      {{ detail }}
    </p>
    <div
      v-if="$slots.actions"
      class="state-block__actions"
    >
      <slot name="actions" />
    </div>
  </div>
</template>

<style scoped>
.state-block {
  display: flex;
  min-height: 180px;
  align-items: center;
  justify-content: center;
  flex-direction: column;
  padding: var(--space-8) var(--space-4);
  color: var(--text-secondary);
  text-align: center;
}

.state-block__spinner {
  width: 24px;
  height: 24px;
  margin-bottom: var(--space-3);
  border: 2px solid var(--border-primary);
  border-top-color: var(--brand-teal);
  border-radius: 50%;
  animation: state-spin 0.8s linear infinite;
}

.state-block__mark {
  display: grid;
  width: 28px;
  height: 28px;
  place-items: center;
  margin-bottom: var(--space-3);
  border: 1px solid currentColor;
  border-radius: 50%;
  color: var(--brand-teal);
  font-size: var(--font-lg);
}

.state-error .state-block__mark { color: var(--up); }

.state-block__title { color: var(--text-primary); font-size: var(--font-md); }
.state-block__detail { max-width: 420px; margin: var(--space-2) 0 0; color: var(--text-tertiary); font-size: var(--font-sm); }
.state-block__actions { margin-top: var(--space-4); }

@keyframes state-spin { to { transform: rotate(360deg); } }
@media (prefers-reduced-motion: reduce) { .state-block__spinner { animation: none; } }
</style>
