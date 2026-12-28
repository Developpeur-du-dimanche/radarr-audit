<script lang="ts">
  import type { Action, FileSummary } from './api'
  import Badge from './Badge.svelte'
  import { formatChange, formatDateTime, formatSize } from './format'
  import { actionKinds, actionStates, verdicts } from './labels'

  let { action, showMovie = false }: { action: Action; showMovie?: boolean } = $props()

  const state = $derived(actionStates[action.state])
  const percent = $derived(Math.round(action.progress * 100))
  const change = $derived(formatChange(action.before?.sizeBytes ?? null, action.after?.sizeBytes ?? null))
</script>

{#snippet file(title: string, f: FileSummary | null, extra: string)}
  <div class="file">
    <p class="muted small">{title}</p>
    {#if f}
      <Badge label={verdicts[f.verdict]} />
      <p class="small">
        {f.quality}{f.codec ? `, ${f.codec}` : ''}{f.width ? `, ${f.width}×${f.height}` : ''}, {formatSize(f.sizeBytes)}{extra}{f.score === null ? '' : `, score ${f.score}`}
      </p>
      <p class="small">{f.problems.length ? `Défauts : ${f.problems.join(', ')}` : 'Aucun défaut notable'}</p>
    {:else}
      <p class="small">Aucun fichier</p>
    {/if}
  </div>
{/snippet}

<div class="action">
  <div class="row">
    {#if showMovie}<h3><a href="/films/{action.movieId}">{action.movieTitle}</a></h3>{/if}
    <Badge label={state} />
    <span class="muted small">{actionKinds[action.kind]}, {formatDateTime(action.createdAt)}</span>
  </div>
  {#if action.release}
    <p class="break">{action.release}</p>
    <p class="small muted">
      {[action.quality, action.sizeBytes ? formatSize(action.sizeBytes) : '', action.indexer].filter(Boolean).join(', ')}
    </p>
  {/if}
  {#if action.state === 'DOWNLOADING'}
    <div class="row">
      <progress max="100" value={percent} aria-label="Progression du téléchargement"></progress><span class="num small">{percent} %</span>
    </div>
  {/if}
  {#if action.message}<p class="break">{action.message}</p>{/if}
  {#if state.help}<p class="small muted">{state.help}</p>{/if}
  {#if action.state === 'IMPORTED' && action.after}
    <div class="files">{@render file('Avant', action.before, '')}{@render file('Après', action.after, change ? ` (${change})` : '')}</div>
  {/if}
</div>

<style>
  .action { display: grid; gap: .4rem; min-width: 0; }
  progress { flex: 1; max-width: 24rem; accent-color: var(--bar); }
  .files { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 18rem), 1fr)); gap: .75rem 1.5rem; margin-top: .4rem; }
  .file { display: grid; gap: .2rem; align-content: start; justify-items: start; }
</style>
