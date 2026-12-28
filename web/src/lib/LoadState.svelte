<script lang="ts" generics="T">
  import type { Snippet } from 'svelte'
  import type { Resource } from './resource.svelte'

  let { resource, retry, children }: { resource: Resource<T>; retry: () => void; children: Snippet<[T]> } = $props()
</script>

{#if resource.error}
  <div class="card stack" role="alert">
    <div>
      <h2>Chargement impossible</h2>
      <p>{resource.error.message}</p>
      {#if resource.data !== null}<p class="muted small">Les données affichées dessous peuvent être anciennes.</p>{/if}
    </div>
    <div><button onclick={retry}>Réessayer</button></div>
  </div>
{/if}
{#if resource.data !== null}
  <div class="stack" aria-busy={resource.loading}>{@render children(resource.data)}</div>
{:else if resource.loading}
  <p class="card muted" role="status">Chargement…</p>
{/if}
