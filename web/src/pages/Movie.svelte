<script lang="ts">
  import { api, type Finding, type ImportInfo, type MovieDetail } from '../lib/api'
  import Badge from '../lib/Badge.svelte'
  import { formatBitrate, formatChange, formatDateTime, formatDuration, formatSize, plural } from '../lib/format'
  import { attemptStatuses, bases, dynamicRangeLabel, eventLabel, histories, languageLabel, outcomes, reasonLabel, severities, verdicts } from '../lib/labels'
  import LoadState from '../lib/LoadState.svelte'
  import Redownload from '../lib/Redownload.svelte'
  import { Resource } from '../lib/resource.svelte'
  import { scan } from '../lib/scan.svelte'

  let { id }: { id: string } = $props()

  const movie = new Resource<MovieDetail>()
  const load = () => movie.load((signal) => api.movie(id, signal))
  $effect(() => {
    void scan.version
    return load()
  })
  const by = (data: MovieDetail, status: Finding['status'], accepted = false) =>
    data.allFindings.filter((f) => f.status === status && (f.status !== 'triggered' || (f.accepted ?? false) === accepted))

  let error = $state('')
  /** An empty rule means the whole movie. */
  async function setAccepted(movieId: number, rule: string, accepted: boolean) {
    error = ''
    try {
      await (accepted ? api.accept(movieId, rule) : api.unaccept(movieId, rule))
    } catch (e) {
      error = (e as Error).message
    }
    load()
  }
</script>

<svelte:head><title>{movie.data?.title ?? 'Film'} · radarr-audit</title></svelte:head>

{#snippet finding(movieId: number, f: Finding)}
  <li class="finding">
    <div class="row">
      <h3>{f.label}</h3><Badge label={severities[f.severity]} />
      <button class="quiet" onclick={() => setAccepted(movieId, f.rule, true)} aria-label="Ignorer : {f.label}">Ignorer</button>
    </div>
    <dl class="facts">
      <div><dt>Constaté</dt><dd class="break">{f.observed}</dd></div>
      <div><dt>Attendu</dt><dd class="break">{f.expected}</dd></div>
    </dl>
    {#if f.note}<p class="muted small">{f.note}</p>{/if}
  </li>
{/snippet}

{#snippet version(title: string, v: ImportInfo)}
  <div>
    <p class="muted small">{title}</p>
    <p class="break">{v.release}</p>
    <p class="small">{v.quality}, {formatSize(v.sizeBytes)}{v.scoreAtImport === null ? '' : `, score ${v.scoreAtImport}`}</p>
  </div>
{/snippet}

<div class="stack">
  <p><a href="/bibliotheque" onclick={(e) => { if (history.length > 1 && !e.ctrlKey && !e.metaKey) { e.preventDefault(); history.back() } }}>← Retour</a></p>
  <LoadState resource={movie} retry={load}>
    {#snippet children(data)}
      {const triggered = $derived(by(data, 'triggered'))}
      {const ignored = $derived(by(data, 'triggered', true))}
      {const skipped = $derived(by(data, 'not_evaluable'))}
      {const passed = $derived(by(data, 'passed'))}
      <div class="stack head">
        <h1>{data.title} {#if data.year}<span class="muted">({data.year})</span>{/if}</h1>
        <div class="row">
          <Badge label={verdicts[data.verdict]} title={verdicts[data.verdict].help} />
          {#if data.file || data.redownloads}<span>{histories[data.history].text}{data.redownloads ? ` ${data.redownloads} fois` : ''}</span>{/if}
          <span class="muted">Profil {data.profile || 'introuvable'}</span>
          <a class="button" href={data.radarrUrl} target="_blank" rel="noreferrer">Ouvrir dans Radarr ↗</a>
        </div>
      </div>

      <section class="card">
        <h2>Film</h2>
        <dl class="facts">
          <div><dt>Langue originale</dt><dd>{data.originalLanguage ? languageLabel(data.originalLanguage) : 'inconnue'}</dd></div>
          <div><dt>Suivi Radarr</dt><dd>{data.monitored ? 'Surveillé' : 'Non surveillé'}</dd></div>
          <div><dt>Genres</dt><dd>{data.genres.join(', ') || 'aucun'}</dd></div>
          <div><dt>Tags</dt><dd>{data.tags.join(', ') || 'aucun'}</dd></div>
          {#if data.rootFolder}<div><dt>Dossier racine</dt><dd class="break">{data.rootFolder}</dd></div>{/if}
        </dl>
      </section>

      {#if data.file && data.fileDetails}
        <section class="card">
          <div class="row title">
            <h2>Constats</h2>
            {#if triggered.length}<button class="quiet" onclick={() => setAccepted(data.id, '', true)}>Accepter ce fichier tel quel</button>{/if}
          </div>
          {#if error}<p role="alert" class="break">✕ {error}</p>{/if}
          {#if data.accepted}
            <div class="row accepted">
              <p>✓ Vous acceptez ce fichier tel quel. Il sera de nouveau audité si le fichier change.</p>
              <button class="quiet" onclick={() => setAccepted(data.id, '', false)}>Ne plus accepter</button>
            </div>
          {/if}
          {#if triggered.length}
            <ul class="stack">{#each triggered as f (f.rule)}{@render finding(data.id, f)}{/each}</ul>
          {:else}
            <p>{ignored.length ? 'Aucun autre défaut relevé.' : 'Aucun défaut relevé.'}</p>
          {/if}
          {#if ignored.length}
            <details open>
              <summary>{plural(ignored.length, 'constat ignoré', 'constats ignorés')}</summary>
              <ul class="plain">
                {#each ignored as f (f.rule)}
                  <li class="row">
                    <span class="break">– <strong>{f.label}</strong> : {f.observed}</span>
                    {#if !data.accepted}<button class="quiet" onclick={() => setAccepted(data.id, f.rule, false)} aria-label="Ne plus ignorer : {f.label}">Ne plus ignorer</button>{/if}
                  </li>
                {/each}
              </ul>
              <p class="muted small">Sans effet sur le verdict tant que le fichier reste le même.</p>
            </details>
          {/if}
          {#if skipped.length}
            <details open={data.verdict === 'UNKNOWN'}>
              <summary>{plural(skipped.length, 'règle non évaluable', 'règles non évaluables')}</summary>
              <ul class="plain">{#each skipped as f (f.rule)}<li>? <strong>{f.label}</strong> : {f.note}</li>{/each}</ul>
            </details>
          {/if}
          {#if passed.length}
            <details>
              <summary>{plural(passed.length, 'règle respectée', 'règles respectées')}</summary>
              <ul class="plain">{#each passed as f (f.rule)}<li class="break">✓ <strong>{f.label}</strong>{f.observed ? ` : ${f.observed}` : ''}{f.note ? ` (${f.note})` : ''}</li>{/each}</ul>
            </details>
          {/if}
        </section>
      {:else}
        <section class="card"><p>Ce film n’a pas de fichier : il n’est pas audité.</p></section>
      {/if}

      <Redownload movie={data} />

      {#if data.file && data.fileDetails}
        {const info = $derived(data.fileDetails.mediaInfo)}
        <section class="card">
          <h2>Fichier actuel</h2>
          <dl class="facts">
            <div><dt>Qualité</dt><dd>{data.file.quality}</dd></div>
            <div><dt>Taille</dt><dd>{formatSize(data.file.sizeBytes)}</dd></div>
            <div><dt>Score actuel</dt><dd>{data.file.customFormatScore ?? 'non fourni'}</dd></div>
            <div><dt>Ajouté</dt><dd>{formatDateTime(data.file.addedAt)}</dd></div>
            {#if info}
              <div><dt>Résolution</dt><dd>{info.width ? `${info.width}×${info.height}` : 'inconnue'}</dd></div>
              <div><dt>Vidéo</dt><dd>{data.file.codec === 'inconnu' ? 'codec inconnu' : data.file.codec}{info.videoBitDepth ? ` ${info.videoBitDepth} bits` : ''} {dynamicRangeLabel(info.dynamicRangeType || info.dynamicRange)}</dd></div>
              <div><dt>Débit vidéo</dt><dd>{info.videoBitrate ? formatBitrate(info.videoBitrate) : 'non fourni par Radarr'}</dd></div>
              <div><dt>Durée</dt><dd>{formatDuration(info.durationSeconds)}{data.runtimeMinutes ? ` (officielle : ${formatDuration(data.runtimeMinutes * 60)})` : ''}</dd></div>
            {/if}
            <div class="wide"><dt>Nom du fichier</dt><dd class="break">{data.fileDetails.relativePath}</dd></div>
            {#if data.fileDetails.sceneName}<div class="wide"><dt>Release</dt><dd class="break">{data.fileDetails.sceneName}</dd></div>{/if}
            {#if data.fileDetails.customFormats.length}<div class="wide"><dt>Custom formats</dt><dd>{data.fileDetails.customFormats.join(', ')}</dd></div>{/if}
            {#if info}
              <div class="wide"><dt>Pistes audio</dt><dd>
                {#each info.audio as a, i (i)}
                  <span class="line">{a.language || 'langue inconnue'}{a.title ? ` « ${a.title} »` : ''}{a.codec ? `, ${a.codec}` : ''}{a.channels ? ` ${a.channels.toFixed(1)}` : ''}{a.bitrate ? `, ${formatBitrate(a.bitrate)}` : ''}</span>
                {:else}aucune détectée{/each}
              </dd></div>
              <div class="wide"><dt>Sous-titres</dt><dd>{info.subtitles.map((s) => (s.language || 'inconnue') + (s.forced ? ' (forcés)' : '')).join(', ') || 'aucun'}</dd></div>
            {/if}
          </dl>
          {#if !info}<p class="muted">Radarr n’a jamais analysé ce fichier : pistes, codec et durée sont inconnus.</p>{/if}
        </section>
      {/if}

      <section class="card">
        <h2>Retéléchargements</h2>
        {#if data.redownloadList.length}
          <ul class="stack">
            {#each data.redownloadList as r (r.new.date)}
              {const size = $derived(formatChange(r.old.sizeBytes, r.new.sizeBytes))}
              <li class="finding">
                <div class="row">
                  <h3>{formatDateTime(r.new.date)}</h3>
                  <Badge label={outcomes[r.outcome]} />
                  <span class="muted small">{bases[r.basis]}</span>
                </div>
                <div class="versions">{@render version('Avant', r.old)}{@render version('Après', r.new)}</div>
                <p class="muted small">
                  {size ? `${size} de taille. ` : ''}{r.deletionReason ? `Ancien fichier : ${reasonLabel(r.deletionReason)}.` : 'Radarr n’a pas enregistré la suppression de l’ancien fichier.'}
                </p>
              </li>
            {/each}
          </ul>
          <p class="muted small note">Les scores sont ceux calculés au moment de l’import. Le score actuel suit le profil d’aujourd’hui et n’est pas comparable.</p>
        {:else if data.history === 'UNKNOWN'}
          <p>Origine inconnue : ce fichier n’a aucun import dans l’historique de Radarr (ajout manuel, ou film retiré puis réajouté).</p>
        {:else}
          <p>Aucun retéléchargement connu.</p>
        {/if}
        {#if data.replacedUnknownFile}<p class="muted small note">Le premier import connu a remplacé un fichier dont l’origine est inconnue.</p>{/if}
      </section>

      {#if data.attempts.length}
        <section class="card">
          <h2>Tentatives sans import</h2>
          <ul class="stack">
            {#each data.attempts as a, i (i)}
              <li class="finding">
                <div class="row"><h3>{formatDateTime(a.date)}</h3><Badge label={attemptStatuses[a.status]} /></div>
                <p class="break">{a.release}</p>
                <p class="small muted">{a.quality}, {formatSize(a.sizeBytes)}{a.indexer ? `, ${a.indexer}` : ''}</p>
                {#if a.message}<p class="small break">{a.message}</p>{/if}
              </li>
            {/each}
          </ul>
        </section>
      {/if}

      <section class="card">
        <h2>Chronologie Radarr</h2>
        <ol class="timeline">
          {#each data.timeline as e (e.id)}
            <li>
              <time class="muted small" datetime={e.date}>{formatDateTime(e.date)}</time>
              <div>
                <strong>{eventLabel(e.type)}</strong>{e.reason ? ` : ${reasonLabel(e.reason)}` : ''}
                <span class="muted small break block">{e.sourceTitle} ({e.quality})</span>
                {#if e.message}<span class="small break block">{e.message}</span>{/if}
              </div>
            </li>
          {:else}
            <li class="muted">Aucun événement.</li>
          {/each}
        </ol>
      </section>
    {/snippet}
  </LoadState>
</div>

<style>
  .head { gap: .6rem; }
  .title { justify-content: space-between; margin-bottom: .75rem; }
  .title h2 { margin: 0; }
  .accepted { margin-bottom: .75rem; }
  .finding + .finding { border-top: 1px solid var(--line); padding-top: 1rem; }
  .finding { display: grid; gap: .4rem; }
  .facts { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 14rem), 1fr)); gap: .75rem 1.25rem; margin: 0; }
  .wide { grid-column: 1 / -1; }
  dt { font-size: .85rem; color: var(--ink-2); }
  dd { margin: 0; }
  .line, .block { display: block; }
  details { margin-top: 1rem; }
  summary { cursor: pointer; color: var(--accent); }
  .plain { display: grid; gap: .3rem; margin-top: .5rem; }
  .versions { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 18rem), 1fr)); gap: .75rem 1.5rem; }
  .note { margin-top: 1rem; }
  .timeline { display: grid; gap: .75rem; }
  .timeline li { display: grid; grid-template-columns: 11rem minmax(0, 1fr); gap: .1rem 1rem; }
  @media (max-width: 40rem) { .timeline li { grid-template-columns: minmax(0, 1fr); } }
</style>
