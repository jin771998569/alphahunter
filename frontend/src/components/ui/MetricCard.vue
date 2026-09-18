<script setup lang="ts">
withDefaults(
  defineProps<{
    label: string
    value: string
    detail?: string
    direction?: 'up' | 'down' | 'flat'
  }>(),
  { direction: 'flat' },
)
</script>

<template>
  <article
    class="metric-card"
    :class="`is-${direction}`"
    data-test="metric-card"
  >
    <div class="metric-card__label">
      {{ label }}
    </div>
    <div class="metric-card__value mono">
      {{ value }}
    </div>
    <div
      v-if="detail"
      class="metric-card__detail"
    >
      {{ detail }}
    </div>
    <div
      v-if="$slots.default"
      class="metric-card__extra"
    >
      <slot />
    </div>
  </article>
</template>

<style scoped>
.metric-card {
  min-width: 0;
  padding: var(--space-4);
  background: var(--surface-subtle, var(--bg-tertiary));
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-md);
}

.metric-card__label {
  color: var(--text-secondary);
  font-size: var(--font-sm);
}

.metric-card__value {
  overflow: hidden;
  margin-top: var(--space-2);
  color: var(--text-primary);
  font-size: var(--font-2xl);
  font-weight: 700;
  line-height: 1.15;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.metric-card.is-up .metric-card__value { color: var(--up); }
.metric-card.is-down .metric-card__value { color: var(--down); }

.metric-card__detail {
  margin-top: var(--space-2);
  color: var(--text-tertiary);
  font-size: var(--font-xs);
}

.metric-card__extra {
  margin-top: var(--space-3);
}
</style>
