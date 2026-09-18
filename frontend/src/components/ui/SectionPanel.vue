<script setup lang="ts">
withDefaults(
  defineProps<{
    title?: string
    meta?: string
    compact?: boolean
  }>(),
  { compact: false },
)
</script>

<template>
  <section
    class="section-panel"
    :class="{ 'is-compact': compact }"
    data-test="section-panel"
  >
    <header
      v-if="title || meta || $slots.actions"
      class="section-panel__head"
    >
      <div class="section-panel__heading">
        <h2
          v-if="title"
          class="section-panel__title"
        >
          {{ title }}
        </h2>
        <span
          v-if="meta"
          class="section-panel__meta"
        >
          {{ meta }}
        </span>
      </div>
      <div
        v-if="$slots.actions"
        class="section-panel__actions"
      >
        <slot name="actions" />
      </div>
    </header>
    <div class="section-panel__body">
      <slot />
    </div>
  </section>
</template>

<style scoped>
.section-panel {
  min-width: 0;
  overflow: hidden;
  background: var(--surface-panel, var(--bg-secondary));
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-sm);
}

.section-panel.is-compact .section-panel__body {
  padding: var(--space-3);
}

.section-panel__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-4);
  min-height: 52px;
  padding: var(--space-3) var(--space-4);
  border-bottom: 1px solid var(--border-secondary);
}

.section-panel__heading {
  display: flex;
  align-items: baseline;
  min-width: 0;
  gap: var(--space-3);
}

.section-panel__title {
  margin: 0;
  color: var(--text-primary);
  font-size: var(--font-md);
  font-weight: 650;
}

.section-panel__meta {
  color: var(--text-tertiary);
  font-size: var(--font-sm);
  white-space: nowrap;
}

.section-panel__actions {
  display: flex;
  align-items: center;
  flex-shrink: 0;
  gap: var(--space-2);
}

.section-panel__body {
  min-width: 0;
  padding: var(--space-4);
}

@media (max-width: 680px) {
  .section-panel__head {
    align-items: flex-start;
    flex-direction: column;
  }
}
</style>
