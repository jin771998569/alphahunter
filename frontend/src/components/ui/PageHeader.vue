<script setup lang="ts">
defineProps<{
  eyebrow?: string
  title: string
  summary?: string
}>()
</script>

<template>
  <header
    class="page-header"
    data-test="page-header"
  >
    <div class="page-header__copy">
      <div
        v-if="eyebrow"
        class="page-header__eyebrow"
      >
        {{ eyebrow }}
      </div>
      <h1 class="page-header__title">
        {{ title }}
      </h1>
      <p
        v-if="summary"
        class="page-header__summary"
      >
        {{ summary }}
      </p>
    </div>
    <div
      v-if="$slots.actions"
      class="page-header__actions"
    >
      <slot name="actions" />
    </div>
  </header>
</template>

<style scoped>
.page-header {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: var(--space-6);
  margin-bottom: var(--space-6);
}

.page-header__copy {
  min-width: 0;
}

.page-header__eyebrow {
  margin-bottom: var(--space-2);
  color: var(--brand-teal);
  font-size: var(--font-xs);
  font-weight: 700;
  letter-spacing: 0.12em;
  text-transform: uppercase;
}

.page-header__title {
  margin: 0;
  color: var(--text-primary);
  font-size: clamp(var(--font-2xl), 2.4vw, var(--font-3xl));
  font-weight: 700;
  letter-spacing: -0.02em;
  line-height: 1.15;
}

.page-header__summary {
  max-width: 680px;
  margin: var(--space-2) 0 0;
  color: var(--text-secondary);
  font-size: var(--font-md);
}

.page-header__actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  flex-wrap: wrap;
  gap: var(--space-2);
}

@media (max-width: 680px) {
  .page-header {
    align-items: stretch;
    flex-direction: column;
    gap: var(--space-4);
  }

  .page-header__actions {
    justify-content: flex-start;
  }
}
</style>
