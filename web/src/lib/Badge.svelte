<script lang="ts">
  import type { Label } from './labels'

  let { label, title }: { label: Label; title?: string } = $props()
</script>

<span class="badge" {title}>
  <span class="icon {label.tone}" aria-hidden="true">{label.icon}</span>{label.text}
</span>

<style>
  .badge { display: inline-flex; align-items: center; gap: .4rem; white-space: nowrap; font-size: .9rem; font-weight: 600; }
  .icon {
    display: inline-grid; place-items: center; flex: none; width: 1.2rem; height: 1.2rem; border-radius: 50%;
    font-size: .75rem; line-height: 1; font-weight: 800; color: #fff; background: var(--neutral);
  }
  .critical { background: var(--critical); }
  .warning { background: var(--warning); color: #0b0b0b; }
  .good { background: var(--good); color: #0b0b0b; }
</style>
