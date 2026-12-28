<script lang="ts">
  import ActionCard from '../lib/ActionCard.svelte'
  import { api, type Action } from '../lib/api'
  import LoadState from '../lib/LoadState.svelte'
  import { Resource } from '../lib/resource.svelte'
  import { scan } from '../lib/scan.svelte'

  const actions = new Resource<Action[]>()
  const load = () => actions.load(api.actions)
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
  li + li { border-top: 1px solid var(--line); padding-top: 1.25rem; }
</style>
