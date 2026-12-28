<script lang="ts">
  import ActionCard from '../lib/ActionCard.svelte'
  import { api, type Action, type Batch } from '../lib/api'
  import Badge from '../lib/Badge.svelte'
  import { plural } from '../lib/format'
  import { batchStatuses } from '../lib/labels'
  import LoadState from '../lib/LoadState.svelte'
  import { Resource } from '../lib/resource.svelte'
  import { scan } from '../lib/scan.svelte'

  const actions = new Resource<Action[]>()
  const batch = new Resource<Batch>()
  const load = () => {
    const stop = [actions.load(api.actions), batch.load(api.batch)]
    return () => stop.forEach((f) => f())
  }
  let error = $state('')
  async function cancel() {
    error = ''
    try {
      await api.cancelBatch()
    } catch (e) {
      error = (e as Error).message
    }
    load()
  }
  $effect(() => {
    void scan.revision
    return load()
  })
</script>

<svelte:head><title>Téléchargements · radarr-audit</title></svelte:head>

{#snippet list(items: Action[])}
  <ul class="stack">
    {#each items as action (action.id)}<li><ActionCard {action} showMovie /></li>{/each}
  </ul>
{/snippet}

<div class="stack">
  <div>
    <h1>Téléchargements</h1>
    <p class="muted">Uniquement ceux demandés depuis radarr-audit. Un téléchargement est réussi quand Radarr a importé le fichier.</p>
  </div>
  {#if batch.data?.startedAt}
    {const data = $derived(batch.data)}
    {const searched = $derived(data.items.filter((i) => i.status === 'DONE').length)}
    {const cancelled = $derived(data.items.some((i) => i.status === 'CANCELLED'))}
    <section class="card">
      <div class="row">
        <h2>Recherche groupée</h2>
        <span class="muted small" role="status">{plural(searched, 'film recherché', 'films recherchés')} sur {data.items.length}{data.running ? `, pause de ${data.delaySeconds} s entre deux films` : cancelled ? ', annulée' : ', terminée'}</span>
        {#if data.running}<button onclick={cancel}>Annuler la suite</button>{/if}
      </div>
      {#if error}<p role="alert">✕ {error}</p>{/if}
      <ul class="batch">
        {#each data.items as item (item.movieId)}
          <li class="row">
            <Badge label={batchStatuses[item.status]} /> <a href="/films/{item.movieId}">{item.movieTitle}</a>
            {#if item.message}<span class="small muted break">{item.message}</span>{/if}
          </li>
        {/each}
      </ul>
    </section>
  {/if}
  <LoadState resource={actions} retry={load}>
    {#snippet children(data)}
      {const active = $derived(data.filter((a) => a.active))}
      {const past = $derived(data.filter((a) => !a.active))}
      <section class="card">
        <h2>En cours</h2>
        {#if active.length}{@render list(active)}{:else}<p>Aucun téléchargement en cours.</p>{/if}
      </section>
      <section class="card">
        <h2>Terminés</h2>
        {#if past.length}
          {@render list(past)}
        {:else}
          <p>Rien pour l’instant. Ouvrir un film de la <a href="/bibliotheque?verdict=REDOWNLOAD">bibliothèque</a> pour le retélécharger.</p>
        {/if}
      </section>
    {/snippet}
  </LoadState>
</div>

<style>
  h2 { margin: 0 0 .5rem; }
  .batch { display: grid; gap: .4rem; }
  .stack > li + li { border-top: 1px solid var(--line); padding-top: 1.25rem; }
</style>
