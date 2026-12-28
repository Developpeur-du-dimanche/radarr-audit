<script lang="ts">
  import { formatDateTime, formatNumber } from './format'
  import { phases } from './labels'
  import { scan } from './scan.svelte'

  const current = $derived(scan.state?.current ?? null)
  const failure = $derived(scan.state?.lastFailure ?? null)
</script>

<button class="primary" onclick={() => scan.start()} disabled={current !== null}>
  {current ? 'Scan en cours…' : 'Lancer un scan'}
</button>

{#snippet messages()}
  {#if current}
    <div class="notice" role="status">
      <span>{phases[current.phase]}{current.total > 0 ? ` : ${formatNumber(current.done)} sur ${formatNumber(current.total)}` : '…'}</span>
      {#if current.total > 0}
        <progress max={current.total} value={current.done} aria-label="Progression du scan"></progress>
      {:else}
        <progress aria-label="Progression du scan"></progress>
      {/if}
    </div>
  {:else if failure}
    <div class="notice" role="alert">
      <span class="break"><strong>✕ Le scan du {formatDateTime(failure.startedAt)} a échoué.</strong> {failure.error}
        {#if scan.state?.lastSuccess}Les résultats précédents sont conservés.{/if}</span>
    </div>
  {/if}
  {#if scan.error}<div class="notice" role="alert"><span>✕ {scan.error}</span></div>{/if}
  {#if !scan.connected}<div class="notice" role="status"><span>! Connexion au serveur perdue, nouvelle tentative…</span></div>{/if}
{/snippet}

<div class="messages">{@render messages()}</div>

<style>
  .messages { order: 10; flex-basis: 100%; display: grid; gap: .5rem; }
  .messages:empty { display: none; }
  .notice { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem 1rem; padding: .5rem .75rem; border: 1px solid var(--line); border-radius: 8px; background: var(--page); font-size: .9rem; }
  progress { flex: 1 1 8rem; height: .5rem; accent-color: var(--bar); }
</style>
