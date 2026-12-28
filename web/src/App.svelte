<script lang="ts">
  import { onMount } from 'svelte'
  import { interceptLinks, router } from './lib/router.svelte'
  import { scan } from './lib/scan.svelte'
  import ScanPanel from './lib/ScanPanel.svelte'
  import Dashboard from './pages/Dashboard.svelte'
  import Downloads from './pages/Downloads.svelte'
  import Library from './pages/Library.svelte'
  import MoviePage from './pages/Movie.svelte'
  import Settings from './pages/Settings.svelte'

  type Theme = 'auto' | 'light' | 'dark'
  const themeKey = 'radarr-audit-theme'
  let theme = $state<Theme>((localStorage.getItem(themeKey) as Theme | null) ?? 'auto')

  $effect(() => {
    if (theme === 'auto') delete document.documentElement.dataset.theme
    else document.documentElement.dataset.theme = theme
    localStorage.setItem(themeKey, theme)
  })

  onMount(() => scan.connect())

  const movieId = $derived(/^\/films\/(\d+)\/?$/.exec(router.path)?.[1])
  const running = $derived(Object.keys(scan.downloads).length)
  const page = $derived(
    router.path === '/' ? 'dashboard' : router.path === '/bibliotheque' ? 'library' : router.path === '/telechargements' ? 'downloads' : router.path === '/reglages' ? 'settings' : movieId ? 'movie' : 'unknown',
  )
</script>

<svelte:document onclick={interceptLinks} />

<a class="skip" href="#contenu">Aller au contenu</a>
<header>
  <div class="bar">
    <a class="brand" href="/">radarr-audit</a>
    <nav aria-label="Navigation principale">
      <a href="/" aria-current={page === 'dashboard' ? 'page' : undefined}>Tableau de bord</a>
      <a href="/bibliotheque" aria-current={page === 'library' ? 'page' : undefined}>Bibliothèque</a>
      <a href="/telechargements" aria-current={page === 'downloads' ? 'page' : undefined}>Téléchargements{#if running}&nbsp;<span class="count">{running}<span class="sr-only"> en cours</span></span>{/if}</a>
      <a href="/reglages" aria-current={page === 'settings' ? 'page' : undefined}>Réglages</a>
    </nav>
    <label class="theme">
      <span class="sr-only">Thème</span>
      <select bind:value={theme}>
        <option value="auto">Thème auto</option>
        <option value="light">Clair</option>
        <option value="dark">Sombre</option>
      </select>
    </label>
    <ScanPanel />
  </div>
</header>

<main id="contenu" tabindex="-1">
  {#if page === 'dashboard'}
    <Dashboard />
  {:else if page === 'library'}
    <Library />
  {:else if page === 'downloads'}
    <Downloads />
  {:else if page === 'settings'}
    <Settings />
  {:else if movieId}
    {#key movieId}<MoviePage id={movieId} />{/key}
  {:else}
    <div class="card stack">
      <h1>Page introuvable</h1>
      <p><a href="/">Revenir au tableau de bord</a></p>
    </div>
  {/if}
</main>

<style>
  header { background: var(--surface); border-bottom: 1px solid var(--line); }
  .bar, main { max-width: 76rem; margin: 0 auto; padding: .75rem 1rem; }
  .bar { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem 1rem; }
  .brand { font-weight: 700; color: var(--ink); text-decoration: none; }
  nav { display: flex; gap: .25rem; margin-right: auto; }
  nav a { padding: .45rem .7rem; border-radius: 8px; color: var(--ink-2); text-decoration: none; }
  nav a:hover { background: var(--surface-hover); }
  nav a[aria-current] { color: var(--ink); font-weight: 600; box-shadow: inset 0 -2px var(--accent); border-radius: 8px 8px 0 0; }
  .count { padding: 0 .45rem; border-radius: 1rem; background: var(--button); color: #fff; font-size: .8rem; font-weight: 700; }
  main { padding-block: 1.5rem 3rem; outline: none; }
  .skip { position: absolute; left: -999px; }
  .skip:focus { left: 1rem; top: .5rem; z-index: 10; background: var(--surface); padding: .5rem; }
  @media (max-width: 40rem) {
    nav { flex-wrap: wrap; }
    .brand { flex-basis: 100%; }
    nav { flex-basis: 100%; }
  }
</style>
