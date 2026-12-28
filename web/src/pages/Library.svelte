<script lang="ts">
  import { untrack } from 'svelte'
  import { api, type HistoryStatus, type MovieList, type Summary, type Verdict } from '../lib/api'
  import Badge from '../lib/Badge.svelte'
  import { change, filterKeys, parseQuery, toggle, toSearch, type FilterKey, type Query, type SortKey } from '../lib/filters'
  import { formatDate, formatNumber, formatSize, plural } from '../lib/format'
  import { histories, severities, verdicts } from '../lib/labels'
  import LoadState from '../lib/LoadState.svelte'
  import { Resource } from '../lib/resource.svelte'
  import { router } from '../lib/router.svelte'
  import { scan } from '../lib/scan.svelte'

  const list = new Resource<MovieList>()
  const summary = new Resource<Summary>()
  const query = $derived(parseQuery(router.search))
  const apiSearch = $derived(toSearch(query))

  const loadList = () => list.load((signal) => api.movies(apiSearch, signal))
  $effect(() => {
    void scan.version
    return loadList()
  })
  $effect(() => {
    void scan.version
    return summary.load(api.summary)
  })

  // The field is typed freely, then copied to the URL after a pause.
  let text = $state(parseQuery(router.search).q)
  let timer: ReturnType<typeof setTimeout> | undefined
  const urlText = $derived(query.q)
  $effect(() => {
    // Back button, cleared filters... The typed text is not a dependency.
    const wanted = urlText
    untrack(() => {
      if (text.trim() !== wanted) text = wanted
    })
  })
  $effect(() => () => clearTimeout(timer))

  const apply = (next: Query, replace = false) => router.go('/bibliotheque' + toSearch(next), replace)
  function search() {
    clearTimeout(timer)
    timer = setTimeout(() => apply(change(query, { q: text }), true), 250)
  }
  function reset() {
    text = ''
    router.go('/bibliotheque')
  }

  const titles: Record<FilterKey, string> = {
    verdict: 'Verdict', history: 'Historique', rule: 'Constat', profile: 'Profil', quality: 'Qualité', codec: 'Codec',
  }
  const sorts: Record<SortKey, string> = {
    title: 'Titre', verdict: 'Verdict', year: 'Année', size: 'Taille', added: 'Date d’ajout', redownloaded: 'Dernier retéléchargement',
  }

  function valueLabel(key: FilterKey, value: string): string {
    if (key === 'verdict') return verdicts[value as Verdict]?.text ?? value
    if (key === 'history') return histories[value as HistoryStatus]?.text ?? value
    if (key === 'rule') return summary.data?.rules.find((r) => r.rule === value)?.label ?? value
    if (value === '') return key === 'profile' ? 'Profil introuvable' : 'Inconnu'
    return value === 'inconnu' ? 'Inconnu' : value
  }
  function options(key: FilterKey, data: Summary) {
    const lists = {
      verdict: data.verdicts, history: data.history, profile: data.profiles, quality: data.qualities, codec: data.codecs,
      rule: data.rules.map((r) => ({ value: r.rule, count: r.count })),
    }
    return lists[key]
  }

  const active = $derived(filterKeys.flatMap((key) => query.filters[key].map((value) => ({ key, value }))))

  function closeMenus(event: Event) {
    const inside = event instanceof KeyboardEvent ? null : (event.target as Element).closest('details')
    if (event instanceof KeyboardEvent && event.key !== 'Escape') return
    for (const menu of document.querySelectorAll<HTMLDetailsElement>('details[name="filtre"][open]')) {
      if (menu !== inside) menu.open = false
    }
  }
</script>

<svelte:window onclick={closeMenus} onkeydown={closeMenus} />

<svelte:head><title>Bibliothèque · radarr-audit</title></svelte:head>

<div class="stack">
  <h1>Bibliothèque</h1>

  <div class="card stack tools">
    <div class="row">
      <label class="search">
        <span class="sr-only">Rechercher un titre</span>
        <input type="search" placeholder="Rechercher un titre" bind:value={text} oninput={search} />
      </label>
      <label class="row">
        <span class="muted small">Trier par</span>
        <select value={query.sort} onchange={(e) => apply(change(query, { sort: e.currentTarget.value as SortKey }))}>
          {#each Object.entries(sorts) as [value, label] (value)}<option {value}>{label}</option>{/each}
        </select>
      </label>
      <button onclick={() => apply(change(query, { order: query.order === 'asc' ? 'desc' : 'asc' }))}>
        {query.order === 'asc' ? '↑ Croissant' : '↓ Décroissant'}
      </button>
    </div>

    {#if summary.data}
      <div class="row">
        {#each filterKeys as key (key)}
          {const choices = $derived(options(key, summary.data))}
          <details name="filtre">
            <summary>{titles[key]}{query.filters[key].length ? ` (${query.filters[key].length})` : ''}</summary>
            <div class="menu">
              {#each choices as { value, count } (value)}
                <label>
                  <input type="checkbox" checked={query.filters[key].includes(value)} onchange={() => apply(toggle(query, key, value))} />
                  <span>{valueLabel(key, value)}</span>
                  <span class="muted num">{formatNumber(count)}</span>
                </label>
              {:else}
                <p class="muted small">Aucune valeur</p>
              {/each}
            </div>
          </details>
        {/each}
      </div>
    {/if}

    {#if active.length || query.q}
      <div class="row">
        {#each active as { key, value } (key + value)}
          <button class="chip" onclick={() => apply(toggle(query, key, value))}>
            {titles[key]} : {valueLabel(key, value)} <span aria-hidden="true">×</span><span class="sr-only">, retirer ce filtre</span>
          </button>
        {/each}
        <button class="chip" onclick={reset}>Tout effacer</button>
      </div>
    {/if}
  </div>

  <LoadState resource={list} retry={loadList}>
    {#snippet children(data)}
      <p class="muted" role="status">{plural(data.total, 'film')}</p>
      {#if data.items.length === 0}
        <div class="card stack">
          {#if active.length || query.q || query.page > 1}
            <p>Aucun film ne correspond à ces critères.</p>
            <div><button onclick={reset}>Effacer les filtres</button></div>
          {:else}
            <p>La bibliothèque est vide. Lancez un scan pour la remplir.</p>
          {/if}
        </div>
      {:else}
        <table>
          <thead>
            <tr><th>Film</th><th>Verdict</th><th>Constats</th><th>Fichier</th><th>Historique</th></tr>
          </thead>
          <tbody>
            {#each data.items as movie (movie.id)}
              {const notable = $derived(movie.findings.filter((f) => f.severity !== 'info'))}
              <tr>
                <td class="title">
                  <a href="/films/{movie.id}">{movie.title}</a>
                  <span class="muted small">{movie.year || 'année inconnue'}</span>
                </td>
                <td><Badge label={verdicts[movie.verdict]} title={verdicts[movie.verdict].help} /></td>
                <td data-label="Constats">
                  {#each notable as finding (finding.rule)}
                    <span class="finding small" title="{severities[finding.severity].text} : {finding.observed}">
                      <span aria-hidden="true">{severities[finding.severity].icon}</span>
                      <span class="sr-only">{severities[finding.severity].text} :</span>
                      {finding.label}
                    </span>
                  {:else}
                    <span class="muted small">{movie.file ? 'Aucun défaut notable' : 'Non audité'}</span>
                  {/each}
                </td>
                <td data-label="Fichier" class="small">
                  {#if movie.file}
                    {movie.file.quality}<br />
                    <span class="muted">{movie.file.codec === 'inconnu' ? 'codec inconnu' : movie.file.codec}, {formatSize(movie.file.sizeBytes)}</span>
                  {:else}<span class="muted">Aucun</span>{/if}
                </td>
                <td data-label="Historique" class="small">
                  {#if !movie.file && !movie.redownloads}
                    <span class="muted">Aucun</span>
                  {:else}
                    {histories[movie.history].text}
                    {#if movie.lastRedownloadAt}<br /><span class="muted">{movie.redownloads} fois, le {formatDate(movie.lastRedownloadAt)}</span>{/if}
                  {/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      {/if}

      {const pages = $derived(Math.max(1, Math.ceil(data.total / data.pageSize)))}
      {#if pages > 1}
        <nav class="row pages" aria-label="Pages">
          <button disabled={query.page <= 1} onclick={() => { apply({ ...query, page: Math.min(query.page - 1, pages) }); scrollTo(0, 0) }}>Précédente</button>
          <span class="num">Page {formatNumber(query.page)} sur {formatNumber(pages)}</span>
          <button disabled={query.page >= pages} onclick={() => { apply({ ...query, page: query.page + 1 }); scrollTo(0, 0) }}>Suivante</button>
        </nav>
      {/if}
    {/snippet}
  </LoadState>
</div>

<style>
  .tools { gap: .75rem; }
  .search { flex: 1 1 14rem; }
  .search input { width: 100%; }
  details { position: relative; }
  summary { cursor: pointer; border: 1px solid var(--line); border-radius: 8px; padding: .4rem .75rem; list-style: none; }
  summary::-webkit-details-marker { display: none; }
  summary::after { content: ' ▾'; color: var(--ink-2); }
  summary:hover, details[open] summary { background: var(--surface-hover); }
  .menu {
    position: absolute; z-index: 5; top: calc(100% + .25rem); left: 0; width: max-content; min-width: 14rem; max-width: min(22rem, 85vw);
    max-height: 20rem; overflow: auto; padding: .4rem; background: var(--surface); border: 1px solid var(--line);
    border-radius: 8px; box-shadow: 0 6px 20px rgb(0 0 0 / .2);
  }
  .menu label { display: grid; grid-template-columns: auto 1fr auto; gap: .6rem; align-items: center; padding: .4rem; border-radius: 6px; cursor: pointer; }
  .menu label:hover { background: var(--surface-hover); }
  .chip { min-height: 2rem; padding: .15rem .7rem; border-radius: 99px; font-size: .875rem; }
  table { width: 100%; border-collapse: collapse; background: var(--surface); border: 1px solid var(--line); }
  th, td { text-align: left; vertical-align: top; padding: .65rem .8rem; border-bottom: 1px solid var(--line); }
  th { font-size: .85rem; color: var(--ink-2); font-weight: 600; }
  tbody tr:hover { background: var(--surface-hover); }
  .title a { font-weight: 600; overflow-wrap: anywhere; }
  .title .muted { display: block; }
  .finding { display: block; }
  .pages { justify-content: center; }
  @media (max-width: 48rem) {
    table { background: none; border: 0; }
    table, tbody { display: grid; gap: .75rem; }
    thead { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
    tr { display: grid; gap: .5rem; padding: .9rem 1rem; background: var(--surface); border: 1px solid var(--line); border-radius: var(--radius); }
    td { padding: 0; border: 0; }
    td[data-label]::before { content: attr(data-label); display: block; font-size: .8rem; color: var(--ink-2); }
    details { position: static; }
    .tools { position: relative; }
    .menu { left: 1rem; right: 1rem; width: auto; max-width: none; top: auto; }
  }
</style>
