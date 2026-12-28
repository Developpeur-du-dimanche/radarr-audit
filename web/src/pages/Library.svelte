<script lang="ts">
  import { untrack } from 'svelte'
  import { SvelteMap } from 'svelte/reactivity'
  import { api, type Batch, type HistoryStatus, type MovieList, type Outcome, type Summary, type Verdict } from '../lib/api'
  import Badge from '../lib/Badge.svelte'
  import { 
    change, extraKeys, filterKeys, mainKeys, parseQuery, rangeKeys, setRange, toggle, toSearch,
    type FilterKey, type Mode, type Query, type RangeKey, type SortKey,
  } from '../lib/filters'
  import { formatDate, formatNumber, formatSize, plural } from '../lib/format'
  import { actionStates, dynamicRangeLabel, histories, languageLabel, outcomes, severities, verdicts } from '../lib/labels'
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

  // Grouped search: only what is ticked one by one, across pages and filters.
  const selected = new SvelteMap<number, string>()
  const batch = new Resource<Batch>()
  $effect(() => batch.load(api.batch))
  const maxMovies = $derived(batch.data?.maxMovies ?? 20)
  let dialog: HTMLDialogElement
  let batchError = $state('')
  let sending = $state(false)
  function select(id: number, title: string, on: boolean) {
    if (on) selected.set(id, title)
    else selected.delete(id)
  }
  async function startBatch() {
    if (sending) return
    sending = true
    batchError = ''
    try {
      await api.startBatch([...selected.keys()])
      dialog.close()
      router.go('/telechargements')
    } catch (error) {
      batchError = (error as Error).message
    }
    sending = false
  }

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
    resolution: 'Résolution réelle', hdr: 'HDR', audio: 'Langue audio', language: 'Langue originale', group: 'Groupe',
    outcome: 'Dernier retéléchargement', monitored: 'Suivi Radarr', tag: 'Tag', genre: 'Genre', rootFolder: 'Dossier racine',
    accepted: 'Exceptions',
  }
  const ranges: Record<RangeKey, { title: string; unit: string; step: string }> = {
    size: { title: 'Taille', unit: ' Go', step: 'any' },
    year: { title: 'Année', unit: '', step: '1' },
    score: { title: 'Score', unit: '', step: '1' },
  }
  const sorts: Record<SortKey, string> = {
    title: 'Titre', verdict: 'Verdict', year: 'Année', size: 'Taille', added: 'Date d’ajout', redownloaded: 'Dernier retéléchargement',
  }

  function valueLabel(key: FilterKey, value: string): string {
    if (key === 'verdict') return verdicts[value as Verdict]?.text ?? value
    if (key === 'history') return histories[value as HistoryStatus]?.text ?? value
    if (key === 'rule') return summary.data?.rules.find((r) => r.rule === value)?.label ?? value
    if (value === '') return key === 'profile' ? 'Profil introuvable' : 'Sans tag'
    if (value === 'inconnu' && key !== 'tag') return 'Inconnu'
    if (key === 'outcome') return outcomes[value as Outcome]?.text ?? value
    if (key === 'accepted') return value === 'true' ? 'Avec constats ignorés' : 'Sans exception'
    if (key === 'monitored') return value === 'true' ? 'Surveillé' : 'Non surveillé'
    if (key === 'audio' || key === 'language') return languageLabel(value)
    if (key === 'hdr') return dynamicRangeLabel(value)
    return value
  }
  function options(key: FilterKey, data: Summary) {
    if (key === 'verdict') return data.verdicts
    if (key === 'history') return data.history
    if (key === 'rule') return data.rules.map((r) => ({ value: r.rule, count: r.count }))
    return data.facets[key] ?? []
  }

  const countOf = (key: FilterKey) => query.filters[key].length + query.excluded[key].length

  // Long lists (release groups, genres...) get their own search field.
  const longList = 12
  let narrowed = $state<Partial<Record<FilterKey, string>>>({})
  const narrow = (key: FilterKey, value: string) =>
    valueLabel(key, value).toLowerCase().includes((narrowed[key] ?? '').trim().toLowerCase())

  const limit = (field: HTMLInputElement) => (Number.isFinite(field.valueAsNumber) ? field.valueAsNumber : null)
  function rangeLabel(key: RangeKey): string {
    const { min, max } = query.ranges[key]
    const show = (n: number) => `${n.toLocaleString('fr-FR', { useGrouping: false })}${ranges[key].unit}`
    if (min !== null && max !== null) return `de ${show(min)} à ${show(max)}`
    return min !== null ? `à partir de ${show(min)}` : `jusqu’à ${show(max ?? 0)}`
  }
  const activeRanges = $derived(rangeKeys.filter((key) => query.ranges[key].min !== null || query.ranges[key].max !== null))
  const extraCount = $derived(activeRanges.length + extraKeys.reduce((n, key) => n + countOf(key), 0))
  // A shared link must show the filters it uses.
  let moreOpen = $state(untrack(() => extraCount > 0))

  const modes: Mode[] = ['filters', 'excluded']
  const active = $derived(
    filterKeys.flatMap((key) => modes.flatMap((mode) => query[mode][key].map((value) => ({ key, value, mode })))),
  )
  const filtered = $derived(active.length > 0 || activeRanges.length > 0 || query.q !== '')

  function closeMenus(event: Event) {
    const inside = event instanceof KeyboardEvent ? null : (event.target as Element).closest('details')
    if (event instanceof KeyboardEvent && event.key !== 'Escape') return
    for (const menu of document.querySelectorAll<HTMLDetailsElement>('details[name="filtre"][open]')) {
      if (menu !== inside) menu.open = false
    }
  }
</script>

<svelte:window onclick={closeMenus} onkeydown={closeMenus} />

{#snippet choice(key: FilterKey, data: Summary)}
  {const choices = $derived(options(key, data))}
  <details name="filtre">
    <summary>{titles[key]}{countOf(key) ? ` (${countOf(key)})` : ''}</summary>
    <div class="menu">
      {#if choices.length > longList}
        <input type="search" placeholder="Chercher" aria-label="Chercher dans {titles[key]}" bind:value={narrowed[key]} />
      {/if}
      {#each choices.filter((c) => narrow(key, c.value)) as { value, count } (value)}
        {const excluded = $derived(query.excluded[key].includes(value))}
        <div class="option">
          <label>
            <input type="checkbox" checked={query.filters[key].includes(value)} onchange={() => apply(toggle(query, key, value))} />
            <span class={['break', { excluded }]}>{valueLabel(key, value)}</span>
            <span class="muted num">{formatNumber(count)}</span>
          </label>
          <button class="exclude" aria-pressed={excluded} aria-label="Exclure {valueLabel(key, value)}"
            onclick={() => apply(toggle(query, key, value, 'excluded'))}>{excluded ? 'Exclu' : 'Exclure'}</button>
        </div>
      {:else}
        <p class="muted small">{choices.length ? 'Aucun résultat' : 'Aucune valeur. Si le filtre est nouveau, relancez un scan.'}</p>
      {/each}
    </div>
  </details>
{/snippet}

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
      {const data = $derived(summary.data)}
      <div class="row">
        {#each mainKeys as key (key)}{@render choice(key, data)}{/each}
        <button aria-expanded={moreOpen} aria-controls="plus-de-filtres" onclick={() => (moreOpen = !moreOpen)}>
          {moreOpen ? 'Moins de filtres' : 'Plus de filtres'}{extraCount ? ` (${extraCount})` : ''}
        </button>
      </div>
      <div class="row" id="plus-de-filtres" hidden={!moreOpen}>
        {#each rangeKeys as key (key)}
          <details name="filtre">
            <summary>{ranges[key].title}{activeRanges.includes(key) ? ' (1)' : ''}</summary>
            <div class="menu range">
              <label>Minimum{ranges[key].unit && ` (${ranges[key].unit.trim()})`}
                <input type="number" step={ranges[key].step} value={query.ranges[key].min}
                  onchange={(e) => apply(setRange(query, key, { ...query.ranges[key], min: limit(e.currentTarget) }))} />
              </label>
              <label>Maximum{ranges[key].unit && ` (${ranges[key].unit.trim()})`}
                <input type="number" step={ranges[key].step} value={query.ranges[key].max}
                  onchange={(e) => apply(setRange(query, key, { ...query.ranges[key], max: limit(e.currentTarget) }))} />
              </label>
            </div>
          </details>
        {/each}
        {#each extraKeys as key (key)}{@render choice(key, data)}{/each}
      </div>
    {/if}

    {#if filtered}
      <div class="row">
        {#each active as { key, value, mode } (mode + key + value)}
          <button class="chip" onclick={() => apply(toggle(query, key, value, mode))}>
            {titles[key]} : {mode === 'excluded' ? 'sauf ' : ''}{valueLabel(key, value)} <span aria-hidden="true">×</span><span class="sr-only">, retirer ce filtre</span>
          </button>
        {/each}
        {#each activeRanges as key (key)}
          <button class="chip" onclick={() => apply(setRange(query, key, { min: null, max: null }))}>
            {ranges[key].title} : {rangeLabel(key)} <span aria-hidden="true">×</span><span class="sr-only">, retirer ce filtre</span>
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
          {#if filtered || query.page > 1}
            <p>Aucun film ne correspond à ces critères.</p>
            <div><button onclick={reset}>Effacer les filtres</button></div>
          {:else}
            <p>La bibliothèque est vide. Lancez un scan pour la remplir.</p>
          {/if}
        </div>
      {:else}
        <table>
          <thead>
            <tr><th><span class="sr-only">Sélection</span></th><th>Film</th><th>Verdict</th><th>Constats</th><th>Fichier</th><th>Historique</th></tr>
          </thead>
          <tbody>
            {#each data.items as movie (movie.id)}
              {const notable = $derived(movie.findings.filter((f) => f.severity !== 'info'))}
              <tr>
                <td class="pick">
                  <input type="checkbox" aria-label="Sélectionner {movie.title}" checked={selected.has(movie.id)}
                    disabled={!selected.has(movie.id) && selected.size >= maxMovies}
                    onchange={(e) => select(movie.id, movie.title, e.currentTarget.checked)} />
                </td>
                <td class="title">
                  <a href="/films/{movie.id}">{movie.title}</a>
                  {const download = $derived(scan.downloads[movie.id])}
                  {#if download}<Badge label={actionStates[download]} title="Téléchargement demandé depuis radarr-audit" />{/if}
                  <span class="muted small">{movie.year || 'année inconnue'}</span>
                </td>
                <td>
                  <Badge label={verdicts[movie.verdict]} title={verdicts[movie.verdict].help} />
                  {#if movie.accepted}<span class="muted small finding">accepté tel quel</span>{/if}
                </td>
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

  {#if selected.size}
    <div class="card row selection" role="region" aria-label="Sélection">
      <p role="status"><strong>{plural(selected.size, 'film sélectionné', 'films sélectionnés')}</strong> <span class="muted small">({maxMovies} au maximum)</span></p>
      <button onclick={() => selected.clear()}>Tout désélectionner</button>
      <button class="primary" onclick={() => { batchError = ''; batch.load(api.batch); dialog.showModal() }}>Recherche automatique…</button>
    </div>
  {/if}
</div>

<dialog bind:this={dialog} aria-labelledby="groupe">
  <div class="stack">
    <h2 id="groupe">Rechercher {plural(selected.size, 'film')} avec Radarr ?</h2>
    <p>Radarr cherche les films un par un et télécharge seul ce qu’il considère comme une amélioration selon leur profil.</p>
    <p class="notice"><span aria-hidden="true">!</span> Pour un film qui respecte déjà son profil, <strong>il est normal que rien ne se passe</strong> : choisir une release depuis sa fiche.</p>
    <ul class="names small">{#each selected as [id, title] (id)}<li>{title}</li>{/each}</ul>
    {#if batch.data}<p class="muted small">Pause de {batch.data.delaySeconds} secondes entre deux films, pour ménager les indexeurs. L’opération peut être annulée depuis la page Téléchargements.</p>{/if}
    {#if batchError}<p role="alert" class="break"><span aria-hidden="true">✕</span> {batchError}</p>{/if}
    <div class="row buttons">
      <button onclick={() => dialog.close()}>Annuler</button>
      <button class="primary" disabled={sending} onclick={startBatch}>Rechercher {plural(selected.size, 'film')}</button>
    </div>
  </div>
</dialog>

<style>
  .tools { gap: .75rem; }
  .selection { position: sticky; bottom: .75rem; z-index: 4; box-shadow: 0 6px 20px rgb(0 0 0 / .25); }
  .selection p { margin-right: auto; }
  .names { list-style: disc; padding-left: 1.4rem; max-height: 12rem; overflow: auto; }
  .pick { width: 1%; }
  .pick input { width: 1.15rem; height: 1.15rem; }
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
  .menu input[type='search'] { width: 100%; margin-bottom: .3rem; }
  .option { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: .4rem; }
  .exclude { min-height: 1.9rem; min-width: 4.6rem; padding: .1rem .5rem; font-size: .8rem; }
  .exclude[aria-pressed='true'] { background: var(--ink); color: var(--surface); border-color: var(--ink); }
  .excluded { text-decoration: line-through; }
  .menu.range { display: grid; gap: .3rem; }
  .menu.range label { grid-template-columns: 1fr 7rem; cursor: default; }
  .menu.range input { font: inherit; color: inherit; background: var(--page); border: 1px solid var(--line); border-radius: 6px; padding: .3rem .5rem; min-width: 0; }
  [hidden] { display: none; }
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
