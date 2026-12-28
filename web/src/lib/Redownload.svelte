<script lang="ts">
  import ActionCard from './ActionCard.svelte'
  import { api, ApiError, type Finding, type MovieDetail, type MovieDownload, type Release } from './api'
  import { formatAge, formatDateTime, formatNumber, formatSize, plural } from './format'
  import Badge from './Badge.svelte'
  import { languageLabel, rejectionLabel, type Label } from './labels'
  import LoadState from './LoadState.svelte'
  import { Resource } from './resource.svelte'
  import { scan } from './scan.svelte'

  let { movie }: { movie: MovieDetail } = $props()

  const pollInterval = 2000
  const firstPage = 25

  const download = new Resource<MovieDownload>()
  const movieId = $derived(movie.id)
  const load = () => download.load((signal) => api.download(movieId, signal))
  $effect(() => {
    void scan.revision
    return load()
  })
  const search = $derived(download.data?.search ?? null)
  // Runs again after each answer, for as long as the search lasts.
  $effect(() => {
    if (!download.data?.search?.running) return
    const timer = setTimeout(load, pollInterval)
    return () => clearTimeout(timer)
  })

  let error = $state('')
  let sending = $state(false)
  let hideRejected = $state(false)
  let showAll = $state(false)
  let choice = $state.raw<Release | 'auto' | null>(null)
  let dialog: HTMLDialogElement

  const busy = $derived(download.data?.action?.active === true)
  const blocked = $derived(busy || download.data?.inQueue === true)
  const matching = $derived((search?.releases ?? []).filter((r) => !hideRejected || !r.rejected))
  const shown = $derived(showAll ? matching : matching.slice(0, firstPage))
  const meetsProfile = $derived(movie.file !== null && movie.allFindings.some((f) => f.rule === 'quality_cutoff' && f.status === 'passed'))

  async function run(request: () => Promise<unknown>) {
    if (sending) return
    sending = true
    error = ''
    try {
      await request()
    } catch (e) {
      error = (e as Error).message
      if (e instanceof ApiError && e.status === 0) error += ' Vérifier la page Téléchargements avant de recommencer.'
    }
    sending = false
    load()
  }

  function startSearch() {
    dialog.close()
    showAll = false
    void run(() => api.search(movieId))
  }

  function ask(what: Release | 'auto') {
    choice = what
    error = ''
    dialog.showModal()
  }

  function confirm() {
    const chosen = choice
    dialog.close()
    if (chosen === 'auto') void run(() => api.autoSearch(movieId))
    else if (chosen) void run(() => api.grab(movieId, chosen.id, chosen.rejected))
  }

  const names = (findings: Finding[]) => findings.map((f) => f.label.replace(/^\p{Lu}(?=\p{Ll})/u, (c) => c.toLowerCase())).join(', ')
  const percent = (change: number) => {
    const rounded = Math.round(change * 100)
    return `${rounded > 0 ? '+' : rounded < 0 ? '−' : ''}${formatNumber(Math.abs(rounded))} %`
  }
  const sizeChange = (r: Release) => (r.sizeChange === null ? '' : ` (${percent(r.sizeChange)} par rapport au fichier actuel)`)
</script>

{#snippet point(label: Label, text: string)}
  <li><Badge {label} /> <span class="break">{text}</span></li>
{/snippet}

{#snippet comparison(r: Release)}
  {#if r.fixes.length || r.introduces.length || r.unsure.length || r.notes.length || r.rejections.length}
    <ul class="points">
      {#if r.fixes.length}{@render point({ text: 'Corrige', icon: '✓', tone: 'good' }, names(r.fixes))}{/if}
      {#if r.introduces.length}
        {@render point({ text: 'Nouveau défaut', icon: '!', tone: r.introduces.some((f) => f.severity === 'critical') ? 'critical' : 'warning' }, names(r.introduces))}
      {/if}
      {#each r.notes as note (note)}{@render point({ text: 'À noter', icon: '!', tone: 'warning' }, note)}{/each}
      {#each r.rejections as reason, i (i)}{@render point({ text: 'Rejetée par Radarr', icon: '✕', tone: 'critical' }, rejectionLabel(reason))}{/each}
      {#if r.unsure.length}{@render point({ text: 'À vérifier après import', icon: '?', tone: 'neutral' }, names(r.unsure))}{/if}
    </ul>
  {/if}
{/snippet}

<section class="card stack">
  <div>
    <h2>Retélécharger</h2>
    <div class="row">
      <button class="primary" onclick={startSearch} disabled={sending || blocked || search?.running}>
        {search && !search.running ? 'Relancer la recherche' : 'Choisir une release'}
      </button>
      <button onclick={() => ask('auto')} disabled={sending || blocked}>Recherche automatique Radarr…</button>
    </div>
    <p class="muted small hint">
      {#if busy}
        Un téléchargement est déjà en cours pour ce film.
      {:else if download.data?.inQueue}
        Ce film est déjà dans la file de téléchargement de Radarr.
      {:else}
        Choisir une release interroge les indexeurs, sans rien télécharger. Une confirmation est toujours demandée avant l’envoi.
      {/if}
      {#if download.data?.inQueue === null}La file de Radarr est illisible pour le moment.{/if}
    </p>
  </div>

  {#if error}<p role="alert" class="notice break"><span aria-hidden="true">✕</span> {error}</p>{/if}

  <LoadState resource={download} retry={load}>
    {#snippet children(data)}
      {#if data.action}
        <div class="part" role="status">
          <h3>{data.action.active ? 'Action en cours' : 'Dernière action'}</h3>
          <ActionCard action={data.action} />
        </div>
      {/if}

      {#if data.search?.running}
        <p class="part" role="status">Recherche en cours chez les indexeurs… Cela peut prendre jusqu’à deux minutes.</p>
      {:else if data.search?.error}
        <p class="part break" role="alert"><span aria-hidden="true">✕</span> La recherche a échoué : {data.search.error}</p>
      {:else if data.search}
        <div class="part">
          <div class="row">
            <h3>{plural(matching.length, 'release')}</h3>
            <span class="muted small">Résultats valables jusqu’au {formatDateTime(data.search.expiresAt)}</span>
            {#if data.search.releases.some((r) => r.rejected)}
              <label class="row small"><input type="checkbox" bind:checked={hideRejected} /> Masquer celles que Radarr rejette</label>
            {/if}
          </div>
          {#if movie.file}
            <p class="small">
              <strong>Fichier actuel :</strong> {movie.file.quality}, {formatSize(movie.file.sizeBytes)}{movie.file.customFormatScore === null ? '' : `, score ${movie.file.customFormatScore}`}
            </p>
          {/if}
          <p class="muted small">Comparaison faite d’après le nom annoncé : elle n’est certaine qu’après l’import.</p>
          <ul>
            {#each shown as r (r.id)}
              <li class={['release', r.recommended && 'recommended']}>
                <div class="info">
                  {#if r.recommended}<p class="small tag"><span aria-hidden="true">★</span> Corrige un défaut du fichier actuel</p>{/if}
                  <h4 class="break">{r.title}</h4>
                  <dl>
                    <div><dt>Qualité</dt><dd>{r.quality}</dd></div>
                    <div><dt>Taille</dt><dd>{formatSize(r.sizeBytes)} {#if r.sizeChange !== null}<span class="muted">({percent(r.sizeChange)})</span>{/if}</dd></div>
                    <div><dt>Score</dt><dd>{r.score}</dd></div>
                    <div><dt>Langues</dt><dd>{r.languages.map(languageLabel).join(', ') || 'inconnues'}</dd></div>
                    {#if r.seeders !== null}<div><dt>Seeders</dt><dd>{r.seeders}</dd></div>{/if}
                    <div><dt>Âge</dt><dd>{formatAge(r.ageHours)}</dd></div>
                    <div><dt>Indexeur</dt><dd class="break">{r.indexer}</dd></div>
                  </dl>
                  {@render comparison(r)}
                  {#if r.customFormats.length}
                    <ul class="formats" aria-label="Custom formats">{#each r.customFormats as name (name)}<li>{name}</li>{/each}</ul>
                  {/if}
                </div>
                {#if r.selectable}
                  <button onclick={() => ask(r)} disabled={sending || blocked} aria-label="Télécharger {r.title}">Télécharger…</button>
                {:else}
                  <span class="muted small other">Non reconnue comme ce film</span>
                {/if}
              </li>
            {:else}
              <li class="muted release">{data.search.releases.length ? 'Toutes les releases sont rejetées par Radarr.' : 'Aucune release trouvée par les indexeurs.'}</li>
            {/each}
          </ul>
          {#if matching.length > shown.length}
            <button onclick={() => (showAll = true)}>Afficher les {matching.length - shown.length} autres</button>
          {/if}
        </div>
      {/if}
    {/snippet}
  </LoadState>
</section>

<dialog bind:this={dialog} aria-labelledby="confirmation" onclose={() => (choice = null)}>
  <div class="stack">
    {#if choice === 'auto'}
      <h2 id="confirmation">Lancer la recherche automatique ?</h2>
      <p>
        Radarr cherche « {movie.title} » et télécharge seul une release, mais uniquement s’il la considère comme une amélioration
        selon le profil {movie.profile || 'du film'}.
      </p>
      {#if meetsProfile}
        <p class="notice">
          <span aria-hidden="true">!</span> Le fichier actuel atteint déjà la qualité visée par ce profil : <strong>il est normal que rien ne se passe</strong>.
          Pour corriger les constats de cet audit, mieux vaut choisir une release.
        </p>
      {:else}
        <p class="muted">S’il ne trouve pas mieux, rien ne se passe et c’est normal.</p>
      {/if}
      <div class="row buttons">
        <button onclick={() => dialog.close()}>Annuler</button>
        <button onclick={startSearch}>Choisir une release</button>
        <button class="primary" onclick={confirm}>Lancer la recherche</button>
      </div>
    {:else if choice}
      <h2 id="confirmation">Télécharger cette release ?</h2>
      <p class="break"><strong>{choice.title}</strong></p>
      <p>{choice.quality}, {formatSize(choice.sizeBytes)}{sizeChange(choice)}, {choice.indexer}</p>
      <div>{@render comparison(choice)}</div>
      {#if choice.rejected}
        <div class="notice">
          <p><strong>Radarr rejette cette release.</strong> Elle peut être téléchargée puis bloquée à l’import.</p>
        </div>
      {/if}
      <p class="muted small">{movie.file ? 'Radarr remplacera le fichier actuel seulement si l’import réussit.' : 'Radarr importera le fichier une fois téléchargé.'}</p>
      <div class="row buttons">
        <button onclick={() => dialog.close()}>Annuler</button>
        <button class="primary" onclick={confirm}>{choice.rejected ? 'Télécharger quand même' : 'Télécharger'}</button>
      </div>
    {/if}
  </div>
</dialog>

<style>
  .hint { margin-top: .5rem; }
  .part { display: grid; gap: .5rem; border-top: 1px solid var(--line); padding-top: 1rem; justify-items: start; }
  .part > * { min-width: 0; max-width: 100%; }
  .part > ul { width: 100%; }
  h4 { margin: 0; font-size: 1rem; font-weight: 600; }
  .release { display: flex; flex-wrap: wrap; align-items: start; gap: .5rem 1rem; padding: 1.1rem .75rem; border-top: 1px solid var(--line); }
  .recommended { box-shadow: inset 3px 0 var(--good); }
  .info { display: grid; gap: .7rem; flex: 1 1 20rem; min-width: 0; }
  .tag { font-weight: 700; }
  .other { max-width: 9rem; }
  dl { display: grid; grid-template-columns: repeat(auto-fill, minmax(7.75rem, 1fr)); gap: .4rem .6rem; margin: 0; }
  dt { font-size: .8rem; color: var(--ink-2); }
  dd { margin: 0; font-variant-numeric: tabular-nums; }
  .points { display: grid; gap: .35rem; }
  .points li { display: flex; flex-wrap: wrap; align-items: baseline; gap: .1rem .6rem; }
  .formats { display: flex; flex-wrap: wrap; gap: .3rem; }
  .formats li { padding: .05rem .5rem; border: 1px solid var(--line); border-radius: 1rem; font-size: .8rem; color: var(--ink-2); }
  .notice { border: 1px solid var(--warning); border-radius: 8px; padding: .6rem .8rem; }
  dialog { width: min(38rem, calc(100vw - 2rem)); border: 1px solid var(--line); border-radius: var(--radius); padding: 1.25rem; background: var(--surface); color: var(--ink); }
  dialog::backdrop { background: rgb(0 0 0 / .5); }
  dialog h2 { margin: 0; }
  .buttons { justify-content: flex-end; }
</style>
