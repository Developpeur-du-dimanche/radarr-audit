<script lang="ts">
  import { api, codecs, resolutions, type Severity, type SettingsPage, type SettingsPreview, type SettingsValues } from '../lib/api'
  import { formatNumber, plural } from '../lib/format'
  import { severities, verdicts } from '../lib/labels'
  import LoadState from '../lib/LoadState.svelte'
  import { Resource } from '../lib/resource.svelte'
  import type { Verdict } from '../lib/api'

  const page = new Resource<SettingsPage>()
  const load = () => page.load(api.settings)
  $effect(load)

  let form = $state<SettingsValues | null>(null)
  let element = $state<HTMLFormElement>()
  $effect(() => {
    if (page.data) form = structuredClone(page.data.current)
  })
  const written = $derived(JSON.stringify(form))
  const dirty = $derived(form !== null && page.data !== null && written !== JSON.stringify(page.data.current))

  // The effect on the library is shown before anything is saved.
  const preview = new Resource<SettingsPreview>()
  let valid = $state(true)
  $effect(() => {
    const values = JSON.parse(written) as SettingsValues | null
    if (!values || !dirty) return
    message = ''
    let stop = () => {}
    const timer = setTimeout(() => {
      valid = element?.checkValidity() ?? true
      if (valid) stop = preview.load((signal) => api.previewSettings(values, signal))
    }, 400)
    return () => {
      clearTimeout(timer)
      stop()
    }
  })

  let message = $state('')
  let error = $state('')
  let saving = $state(false)
  async function save(event: SubmitEvent) {
    event.preventDefault()
    if (!form || saving) return
    saving = true
    error = ''
    try {
      const saved = await api.saveSettings($state.snapshot(form))
      if (page.data) page.data = { ...page.data, current: saved }
      message = 'Réglages enregistrés. Les verdicts sont à jour.'
    } catch (e) {
      error = (e as Error).message
    }
    saving = false
  }

  const codecNames = { h264: 'H.264', hevc: 'HEVC', av1: 'AV1', legacy: 'Anciens (MPEG-2, XviD…)' }
  const severityKeys = Object.keys(severities) as Severity[]
  const countOf = (list: SettingsPreview['before'], verdict: string) => list.find((c) => c.value === verdict)?.count ?? 0
</script>

<svelte:head><title>Réglages · radarr-audit</title></svelte:head>

<div class="stack">
  <div>
    <h1>Réglages</h1>
    <p class="muted">Changer un réglage recalcule les verdicts sans interroger Radarr, et ne lance aucun téléchargement.</p>
  </div>

  <LoadState resource={page} retry={load}>
    {#snippet children(data)}
      {#if form}
        {const values = $derived(form)}
        <form class="stack" bind:this={element} onsubmit={save}>
          <section class="card">
            <h2>Règles</h2>
            <p class="muted small">Un constat critique classe le film « À retélécharger », un avertissement « À améliorer ». Une information n’a pas d’effet.</p>
            <div class="rules">
              {#each data.rules as rule (rule.id)}
                <label>
                  <span>{rule.label}</span>
                  <select bind:value={values.audit.severities[rule.id]}>
                    {#each severityKeys as key (key)}
                      <option value={key}>{severities[key].text}{key === rule.defaultSeverity ? ' (défaut)' : ''}</option>
                    {/each}
                  </select>
                </label>
              {/each}
            </div>
          </section>

          <section class="card stack">
            <h2>Seuils</h2>
            <label class="line">
              <span>Durée minimale du fichier <span class="muted small">en % de la durée officielle, pour « Fichier tronqué »</span></span>
              <input type="number" required min="10" max="100" step="1" value={Math.round(values.audit.minDurationRatio * 100)}
                oninput={(e) => (values.audit.minDurationRatio = e.currentTarget.valueAsNumber / 100)} />
            </label>
            <label class="line">
              <span>Préférer le HEVC au H.264</span>
              <input type="checkbox" bind:checked={values.audit.preferHevc} />
            </label>
            <label class="line">
              <span>Taille maximale d’un remplaçant HEVC <span class="muted small">en nombre de fois la taille du H.264 actuel</span></span>
              <input type="number" required min="1" max="20" step="any" bind:value={values.audit.maxHevcSizeRatio} />
            </label>
            <label class="line">
              <span>Pause entre deux recherches groupées <span class="muted small">en secondes, 5 au minimum</span></span>
              <input type="number" required min="5" max="3600" step="1" bind:value={values.bulkDelaySeconds} />
            </label>
          </section>

          <section class="card">
            <h2>Films voulus en version originale</h2>
            <p class="muted small">L’absence de piste française n’est pas un défaut pour les films portant un de ces tags Radarr.</p>
            <div class="row tags">
              {#each data.tags as tag (tag.id)}
                <label class="row"><input type="checkbox" value={tag.id} bind:group={values.audit.originalVersionTags} /> {tag.label}</label>
              {:else}
                <p>Aucun tag connu. Créez-en un dans Radarr, puis lancez un scan.</p>
              {/each}
            </div>
          </section>

          <section class="card">
            <h2>Débits vidéo acceptables, en kb/s</h2>
            <p class="muted small">
              Ce sont des ordres de grandeur, pas des normes : le débit utile dépend du grain, du mouvement et de l’encodeur.
              Sous le minimum : « Débit vidéo faible ». Au-dessus du maximum : « Fichier surdimensionné ».
            </p>
            <div class="codecs">
              {#each codecs as codec (codec)}
                <fieldset>
                  <legend>{codecNames[codec]}</legend>
                  <div class="limits small muted" aria-hidden="true"><span></span><span>Minimum</span><span>Maximum</span></div>
                  {#each resolutions as resolution (resolution)}
                    {const range = $derived(values.audit.bitrates[codec][resolution])}
                    <div class="limits">
                      <span>{resolution}</span>
                      <input type="number" required min="0" step="1" aria-label="Minimum {codecNames[codec]} {resolution}" bind:value={range.min} />
                      <input type="number" required min={(range.min ?? 0) + 1} max="1000000" step="1" aria-label="Maximum {codecNames[codec]} {resolution}" bind:value={range.max} />
                    </div>
                  {/each}
                </fieldset>
              {/each}
            </div>
          </section>

          <section class={['card stack footer', { dirty }]} aria-label="Aperçu et enregistrement">
            {#if dirty}
              <div role="status">
                {#if !valid}
                  <p>! Une valeur est manquante ou hors limites.</p>
                {:else if preview.error}
                  <p class="break">✕ {preview.error.message}</p>
                {:else if preview.data}
                  <p><strong>{preview.data.changed ? `${plural(preview.data.changed, 'film change', 'films changent')} de verdict` : 'Aucun film ne change de verdict'}</strong>{preview.loading ? ' (calcul…)' : ''}</p>
                  {#if preview.data.changed}
                    <p class="row small counts">
                      {#each preview.data.after as { value, count } (value)}
                        {const old = $derived(countOf(preview.data.before, value))}
                        {#if old !== count}<span>{verdicts[value as Verdict].icon} {verdicts[value as Verdict].text} : {formatNumber(old)} → <strong>{formatNumber(count)}</strong></span>{/if}
                      {/each}
                    </p>
                    <details>
                      <summary class="small">Voir {preview.data.changed > preview.data.examples.length ? `les ${preview.data.examples.length} premiers` : 'lesquels'}</summary>
                      <ul class="small examples">
                        {#each preview.data.examples as e (e.id)}<li><a href="/films/{e.id}" target="_blank">{e.title}</a> : {verdicts[e.from].text} → {verdicts[e.to].text}</li>{/each}
                      </ul>
                    </details>
                  {/if}
                {:else}
                  <p class="muted">Calcul de l’aperçu…</p>
                {/if}
              </div>
            {:else}
              <p class="muted" role="status">{message || 'Aucune modification.'}</p>
            {/if}
            {#if error}<p role="alert" class="break">✕ {error}</p>{/if}
            <div class="row">
              <button class="primary" type="submit" disabled={!dirty || saving}>Enregistrer</button>
              <button type="button" disabled={!dirty} onclick={() => (form = structuredClone(data.current))}>Annuler les modifications</button>
              <button type="button" onclick={() => (form = structuredClone(data.defaults))}>Valeurs par défaut</button>
            </div>
          </section>
        </form>
      {/if}
    {/snippet}
  </LoadState>
</div>

<style>
  .rules { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 26rem), 1fr)); gap: .5rem 2rem; margin-top: .75rem; }
  .rules label, .line { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .3rem 1rem; }
  .line { max-width: 44rem; }
  .line > span { flex: 1 1 16rem; }
  .line .muted { display: block; }
  h2 { margin-bottom: .25rem; }
  input[type='number'] { font: inherit; color: inherit; background: var(--page); border: 1px solid var(--line); border-radius: 6px; padding: .35rem .5rem; width: 7rem; min-width: 0; }
  input:invalid { border-color: var(--critical); }
  input[type='checkbox'] { width: 1.15rem; height: 1.15rem; }
  .tags { margin-top: .75rem; gap: .5rem 1.5rem; }
  .codecs { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 22rem), 1fr)); gap: 1rem 2rem; margin-top: .75rem; }
  fieldset { border: 0; padding: 0; margin: 0; display: grid; gap: .3rem; min-width: 0; }
  legend { font-weight: 600; padding: 0; }
  .limits { display: grid; grid-template-columns: 4rem 1fr 1fr; gap: .5rem; align-items: center; }
  .limits input { width: 100%; }
  .footer { gap: .75rem; }
  .dirty { position: sticky; bottom: .75rem; box-shadow: 0 6px 20px rgb(0 0 0 / .25); }
  .counts { gap: .2rem 1.25rem; }
  .examples { max-height: 10rem; overflow: auto; }
  summary { cursor: pointer; color: var(--accent); }
</style>
