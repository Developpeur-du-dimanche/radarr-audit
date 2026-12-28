<script lang="ts">
  import { api, type HistoryStatus, type Summary, type Verdict } from '../lib/api'
  import Badge from '../lib/Badge.svelte'
  import { libraryLink } from '../lib/filters'
  import { formatDateTime, formatNumber, formatSize, plural } from '../lib/format'
  import { histories, severities, verdicts } from '../lib/labels'
  import LoadState from '../lib/LoadState.svelte'
  import { Resource } from '../lib/resource.svelte'
  import { scan } from '../lib/scan.svelte'

  const summary = new Resource<Summary>()
  const load = () => summary.load(api.summary)
  $effect(() => {
    void scan.version // reload after each scan
    return load()
  })
</script>

<svelte:head><title>Tableau de bord · radarr-audit</title></svelte:head>

<div class="stack">
  <h1>Tableau de bord</h1>
  <LoadState resource={summary} retry={load}>
    {#snippet children(data)}
      {#if !data.lastScan}
        <div class="card stack">
          <div>
            <h2>Aucun scan pour l’instant</h2>
            <p>Lancez un scan pour analyser votre bibliothèque. Il ne fait que lire Radarr : rien n’est modifié ni téléchargé.</p>
          </div>
        </div>
      {:else}
        <p class="muted">
          {plural(data.movies, 'film')}, {formatSize(data.sizeBytes)} occupés. Dernier scan
          {data.lastScan.finishedAt ? `le ${formatDateTime(data.lastScan.finishedAt)}` : ''}
          {data.lastScan.radarrVersion ? `(Radarr ${data.lastScan.radarrVersion})` : ''}.
        </p>

        <section aria-labelledby="verdicts">
          <h2 id="verdicts">Verdicts</h2>
          <ul class="tiles">
            {#each data.verdicts as { value, count } (value)}
              {const label = $derived(verdicts[value as Verdict])}
              <li>
                <a class="card tile" href={libraryLink('verdict', value)}>
                  <Badge {label} />
                  <span class="figure">{formatNumber(count)}</span>
                  <span class="muted small">{label.help}</span>
                </a>
              </li>
            {/each}
          </ul>
        </section>

        <div class="columns">
          <section class="card" aria-labelledby="rules">
            <h2 id="rules">Constats les plus fréquents</h2>
            {#if data.rules.length === 0}
              <p class="muted">Aucun constat : tous les fichiers passent les règles.</p>
            {:else}
              {const highest = $derived(data.rules[0]?.count ?? 1)}
              <ul>
                {#each data.rules as rule (rule.rule)}
                  <li>
                    <a class="rule" href={libraryLink('rule', rule.rule)} title="{rule.label} : {plural(rule.count, 'film')}">
                      <span>{rule.label}</span>
                      <span class="severity"><Badge label={severities[rule.severity]} /></span>
                      <span class="track" aria-hidden="true"><span style:width="{(rule.count / highest) * 100}%"></span></span>
                      <span class="num count">{formatNumber(rule.count)}</span>
                    </a>
                  </li>
                {/each}
              </ul>
            {/if}
          </section>

          <section class="card" aria-labelledby="history">
            <h2 id="history">Historique</h2>
            <ul>
              {#each data.history as { value, count } (value)}
                {const label = $derived(histories[value as HistoryStatus])}
                <li>
                  <a class="line" href={libraryLink('history', value)}>
                    <span>{label.text}<br /><span class="muted small">{label.help}</span></span>
                    <span class="num count">{formatNumber(count)}</span>
                  </a>
                </li>
              {/each}
            </ul>
          </section>
        </div>
      {/if}
    {/snippet}
  </LoadState>
</div>

<style>
  .tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(12rem, 1fr)); gap: .75rem; }
  .tile { display: grid; align-content: start; gap: .15rem; height: 100%; color: inherit; text-decoration: none; }
  .tile:hover, .rule:hover, .line:hover { background: var(--surface-hover); }
  .figure { font-size: 2.25rem; line-height: 1.2; font-weight: 650; }
  .columns { display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 1fr); gap: 1.25rem; align-items: start; }
  .rule, .line { display: grid; align-items: center; gap: .25rem .75rem; padding: .5rem; margin-inline: -.5rem; border-radius: 6px; color: inherit; text-decoration: none; }
  .rule { grid-template-columns: minmax(0, 1fr) 8.5rem minmax(4rem, 10rem) 3.5rem; }
  .line { grid-template-columns: minmax(0, 1fr) auto; }
  .count { text-align: right; font-weight: 600; }
  .track { height: .6rem; border-radius: 0 4px 4px 0; background: var(--track); }
  .track span { display: block; min-width: 3px; height: 100%; border-radius: 0 4px 4px 0; background: var(--bar); }
  @media (max-width: 60rem) { .columns { grid-template-columns: minmax(0, 1fr); } }
  @media (max-width: 40rem) {
    .tiles { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .rule { grid-template-columns: minmax(0, 1fr) auto; }
    .rule .count { grid-area: 1 / 2; }
    .track { grid-column: 1 / -1; }
    .severity { grid-row: 2; }
  }
</style>
