<script setup lang="ts">
withDefaults(
  defineProps<{
    label: string
    tone?: 'brand' | 'up' | 'down' | 'warning' | 'neutral' | 'info'
  }>(),
  { tone: 'neutral' },
)
</script>

<template>
  <span
    class="signal-tag"
    :class="`tone-${tone}`"
    data-test="signal-tag"
  >
    <span class="signal-tag__dot" aria-hidden="true" />
    {{ label }}
  </span>
</template>

<style scoped>
.signal-tag {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 8px;
  border: 1px solid var(--border-secondary);
  border-radius: 999px;
  font-size: var(--font-xs);
  font-weight: 650;
  white-space: nowrap;
}

.signal-tag__dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
}

.tone-brand { color: var(--brand-teal); background: var(--brand-teal-soft, var(--brand-soft)); border-color: rgba(53, 208, 177, 0.26); }
.tone-up { color: var(--up); background: var(--up-soft); }
.tone-down { color: var(--down); background: var(--down-soft); }
.tone-warning { color: var(--warning); background: rgba(245, 166, 35, 0.12); }
.tone-info { color: var(--info); background: var(--brand-soft); }
.tone-neutral { color: var(--text-secondary); background: var(--bg-tertiary); }
</style>
