# CLAUDE.md — radarr-audit

Nom provisoire. Webui self-hosted qui audite une bibliothèque Radarr et répond, pour chaque film, à trois questions :

1. A-t-il déjà été retéléchargé, quand, et avec quel gain ?
2. Mérite-t-il d'être retéléchargé, et pourquoi ?
3. Est-il bon tel quel ?

Si un film doit ou pourrait être retéléchargé, l'action se lance depuis l'outil, via Radarr.

## Règles non négociables

- **Un scan est strictement en lecture seule.** Il n'émet que des `GET` vers Radarr et n'interroge jamais les indexeurs.
- **Aucun téléchargement sans clic explicite de l'utilisateur.** Pas de mode automatique, pas de tâche planifiée qui télécharge.
- **Ne jamais supprimer un fichier film**, ni avant ni après un grab. Radarr remplace l'ancien fichier à l'import.
- **Ne jamais modifier la configuration Radarr** (profils, custom formats, tags, films).
- **Chaque verdict est explicable** : règle, valeur constatée, valeur attendue. Jamais de score opaque seul.
- **Donnée absente ≠ film mauvais.** Une règle sans donnée renvoie « non évaluable ».
- **Secrets** : la clé API reste côté serveur. Les champs `downloadUrl`, `magnetUrl` et `guid` peuvent contenir un passkey de tracker : ne jamais les logger ni les envoyer au navigateur.
- **Les tests n'appellent jamais un vrai Radarr**, seulement `httptest` et des fixtures anonymisées.

## Stack

| Élément | Choix |
|---|---|
| Backend | Go, `net/http` (routeur standard), `log/slog` |
| Stockage | SQLite via `modernc.org/sqlite` (sans CGO), migrations SQL embarquées |
| Frontend | Svelte 5 + TypeScript + Vite, SPA statique embarquée avec `embed` |
| Temps réel | Server-Sent Events (progression du scan, suivi des téléchargements) |
| Livraison | Un binaire, une image Docker multi-stage non-root, un `compose.yaml` |

Pas de framework web Go, d'ORM, de Redis ni de microservice. Toute nouvelle dépendance doit être justifiée.

## Arborescence

```
cmd/radarr-audit/     main, câblage, arrêt propre
internal/config/      variables d'environnement + validation
internal/radarr/      client HTTP typé, aucun métier
internal/audit/       règles et verdict : fonctions pures, sans I/O
internal/history/     reconstruction des retéléchargements : fonctions pures
internal/scan/        orchestration d'un scan
internal/download/    recherche, grab, suivi
internal/store/       SQLite
internal/api/         handlers HTTP, DTO, SSE
web/                  frontend Svelte
testdata/             fixtures JSON Radarr
```

`audit` et `history` n'importent ni `radarr`, ni `store`, ni `api`. Le mapping se fait dans `scan`.

## Modèle métier

Un film peut avoir été retéléchargé **et** être encore mauvais. Il y a donc deux axes indépendants, à ne jamais fusionner en un seul statut.

### Axe 1 : verdict

| Verdict | Condition |
|---|---|
| `REDOWNLOAD` | Au moins un constat `critical` |
| `CANDIDATE` | Au moins un constat `warning`, aucun `critical` |
| `OK` | Aucun `critical` ni `warning` (les `info` sont autorisés) |
| `UNKNOWN` | Fichier présent, mais données insuffisantes et aucun constat bloquant |
| `MISSING` | Pas de fichier : hors audit, compté à part |

Un téléchargement en cours est un badge superposé, pas un verdict.

L'utilisateur peut **ignorer** un film ou une règle pour un film (« je l'accepte ainsi »). L'exception est liée au `movieFileId` : elle expire si le fichier change.

### Axe 2 : historique

- `NEVER` : un seul import connu
- `REDOWNLOADED` : au moins deux imports `downloadFolderImported` distincts
- `UNKNOWN` : fichier présent sans aucun import dans l'historique (ajout manuel, film retiré puis réajouté)

Pour chaque retéléchargement : date, ancienne et nouvelle release, qualité, taille, score CF, et le résultat (`IMPROVED`, `EQUIVALENT`, `DEGRADED`).

Pièges :

- Un `grabbed` sans import n'est pas un retéléchargement. L'afficher comme tentative, échouée ou non.
- `movieFileDeleted` avec `data.reason = Upgrade` confirme un remplacement. `Manual` ou `MissingFromDisk` suivi d'un import est aussi un retéléchargement, mais pas un upgrade.
- **Tdarr réencode des fichiers** : un changement de taille ou de codec sans nouvel import n'est jamais un retéléchargement.
- Dédupliquer les imports par `downloadId` quand il existe, sinon par `data.fileId`.

## Règles d'audit

Chaque règle est une fonction pure `(Movie, File, Profile, Settings) -> Finding`, avec un identifiant stable, une sévérité et des seuils modifiables dans l'interface.

| ID | Constat | Sévérité par défaut |
|---|---|---|
| `bad_source` | Source CAM, telesync, telecine, workprint, ou modifier screener | critical |
| `truncated` | Durée du fichier < 85 % de `movie.runtime` | critical |
| `is_3d` | Release 3D | critical |
| `missing_french` | Aucune piste audio française | critical |
| `quality_not_allowed` | Qualité non autorisée par le profil | critical |
| `cf_below_min` | Score CF < `minFormatScore` du profil | critical |
| `quality_cutoff` | `qualityCutoffNotMet = true` | warning |
| `low_bitrate` | Débit vidéo sous le seuil (résolution × codec) | warning |
| `resolution_mismatch` | Résolution réelle nettement sous la qualité annoncée | warning |
| `oversized` | Débit très au-dessus du seuil haut | warning |
| `vfq_only` | Seule piste française identifiée comme VFQ | warning |
| `legacy_codec` | MPEG-2, XviD, DivX, VC-1 | warning |
| `h264` | H.264 alors que le HEVC est préféré | info |
| `cf_below_cutoff` | Score CF < `cutoffFormatScore` | info |

Précisions importantes :

- **`cf_below_cutoff` reste en `info`.** Beaucoup de profils fixent un cutoff à 10000, jamais atteint : en `warning`, toute la bibliothèque serait signalée.
- **HEVC préféré, mais pas à n'importe quel prix** : ne pas recommander un HEVC beaucoup plus lourd que le H.264 en place (ex. 30 Go contre 5 Go). Ratio maximal configurable, 1,5 par défaut.
- **Film français** (`originalLanguage`) : l'absence de MULTI n'est pas un défaut.
- **`missing_french`** : lire les pistes de `mediaInfo`, pas le nom de la release. Accepter `fre` et `fra`. Une piste sans langue (`und`) rend la règle non évaluable. Prévoir une exception par film ou par tag Radarr pour les films voulus en VO.
- **`vfq_only`** : à déduire du titre de piste ou du nom de release. Sans marqueur, ne rien conclure.
- **`low_bitrate`** : `videoBitrate` vaut souvent 0. Estimer alors avec `taille × 8 / durée - audio` et signaler l'estimation. Seuils distincts par codec : un bon HEVC est normalement plus léger.
- **`truncated`** : tolérer l'accélération PAL (4 %) et les montages différents. Non évaluable si `runtime = 0`.
- **Résolution** : raisonner sur la largeur autant que la hauteur. Un film scope en 1920x800 est bien du 1080p.

Les seuils de débit par défaut sont regroupés dans un seul fichier, commentés, et présentés comme heuristiques.

## API Radarr v3

Référence : `https://raw.githubusercontent.com/Radarr/Radarr/develop/src/Radarr.Api.V3/openapi.json`. La consulter avant d'ajouter un appel, ne pas deviner un champ. Authentification par l'en-tête `X-Api-Key`, jamais dans l'URL.

| Besoin | Appel |
|---|---|
| Test de connexion | `GET /api/v3/system/status` |
| Films | `GET /api/v3/movie` |
| Fichiers et scores CF | `GET /api/v3/moviefile?movieId=1&movieId=2` |
| Profils | `GET /api/v3/qualityprofile` |
| Historique complet | `GET /api/v3/history?page=1&pageSize=1000&sortKey=date&sortDirection=ascending` |
| Historique incrémental | `GET /api/v3/history/since?date=...` |
| File d'attente | `GET /api/v3/queue?includeMovie=false` |
| Recherche automatique | `POST /api/v3/command` avec `{"name":"MoviesSearch","movieIds":[1]}` |
| État d'une commande | `GET /api/v3/command/{id}` |
| Recherche interactive | `GET /api/v3/release?movieId=1` |
| Grab d'une release | `POST /api/v3/release` avec `{"guid":"...","indexerId":1}` |

Comportements vérifiés dans le code source de Radarr :

- **`GET /movie` ne calcule pas les custom formats du `movieFile` imbriqué.** Utiliser `GET /moviefile`, par lots d'environ 100 `movieId`. Un score lu dans `/movie` est faux, pas nul.
- `qualityCutoffNotMet` ne concerne que la qualité, pas le score CF.
- Si `upgradeAllowed = false`, Radarr compare à la première qualité autorisée, pas au `cutoff`.
- `data` dans l'historique est un dictionnaire de **chaînes**, nombres compris. Lire les clés sans tenir compte de la casse.
- Le score CF de l'historique est figé à l'époque. Celui de `/moviefile` est recalculé avec le profil actuel. Ne pas les comparer sans l'indiquer.
- Supprimer un film de Radarr supprime aussi son historique.
- Les releases d'une recherche interactive restent en cache **30 minutes**. Ensuite, `POST /release` répond 404 : proposer de relancer la recherche.
- `POST /release` répond 409 si l'indexeur n'a pas pu fournir la release.

## Retéléchargement

Deux actions sur chaque film `REDOWNLOAD` ou `CANDIDATE`, également disponibles sur les autres :

### 1. Choisir une release (action principale)

1. Lancer la recherche interactive. Elle peut être lente : timeout dédié de 120 s et état de chargement.
2. Afficher titre, qualité, taille, score CF, langues, indexeur, seeders, âge et motifs de rejet Radarr.
3. Comparer chaque release au fichier actuel : « corrige : VF absente, débit faible », « +40 % de taille ».
4. Mettre en avant les releases qui corrigent les constats, sans les choisir à la place de l'utilisateur.
5. Demander confirmation, puis faire le grab.

Le navigateur reçoit un identifiant opaque. Le serveur conserve la correspondance vers `guid` + `indexerId` pendant 30 minutes maximum.

### 2. Recherche automatique Radarr

Radarr ne télécharge que s'il considère la release comme un upgrade selon son profil. Pour un film conforme au profil mais signalé par nos règles, **il est normal que rien ne se passe**. L'interface doit le dire avant le clic et orienter vers l'action 1.

### Dans les deux cas

- Refuser l'action si le film est déjà en file d'attente, et empêcher le double clic (verrou par film côté serveur).
- Une release rejetée par Radarr reste sélectionnable avec un avertissement : elle peut être téléchargée puis bloquée à l'import.
- Suivre la file jusqu'à l'import. Afficher `importBlocked`, `failedPending`, `failed` et leurs messages.
- Le succès, c'est l'**import**, pas l'envoi au client. Une fois importé, réanalyser le film et afficher avant/après.
- Journaliser chaque action en base : film, release, date, résultat.
- **Actions groupées** : recherche automatique uniquement, sur sélection manuelle, avec confirmation du nombre. 20 films maximum, un par un avec un délai configurable, annulable. Le but est de ne pas se faire bannir des indexeurs.

## Interface

En français, responsive, thème clair et sombre.

- **Tableau de bord** : nombre de films par verdict, retéléchargés, espace occupé, constats les plus fréquents, date du dernier scan. Chaque chiffre mène à la liste filtrée.
- **Bibliothèque** : filtres combinables (verdict, historique, règle, profil, qualité, codec), recherche, tri, sélection multiple. Fluide avec 5 000 films (virtualisation ou pagination serveur). Les filtres vivent dans l'URL.
- **Fiche film** : fichier actuel, constats détaillés, chronologie des téléchargements, actions, lien vers Radarr.
- **Téléchargements** : actions en cours et passées.
- **Réglages** : règles, sévérités et seuils, avec aperçu de l'impact avant enregistrement. Modifier un seuil recalcule les verdicts depuis SQLite, sans rescanner Radarr.

Ne jamais coder une information uniquement par la couleur. Prévoir les états vide, chargement et erreur partout.

## Scan

- Manuel, plus planification optionnelle (lecture seule).
- Un seul scan à la fois. Un second appel renvoie le scan en cours.
- Le résultat est écrit dans une transaction : un scan qui échoue ne détruit pas le précédent.
- Premier scan : historique complet. Ensuite : incrémental avec une heure de recouvrement et upsert par `id`.
- `GET` : 3 essais avec backoff sur erreurs réseau et 5xx. **Jamais de retry automatique sur un `POST`** : risque de double téléchargement.
- Au plus 4 requêtes simultanées vers Radarr.

## Configuration

| Variable | Défaut | Rôle |
|---|---|---|
| `RADARR_URL` | obligatoire | URL interne, sous-chemin accepté (`http://radarr:7878/radarr`) |
| `RADARR_PUBLIC_URL` | `RADARR_URL` | Liens ouverts par le navigateur |
| `RADARR_API_KEY` | obligatoire | Ou `RADARR_API_KEY_FILE` |
| `LISTEN_ADDR` | `:8080` | Adresse d'écoute |
| `DATA_DIR` | `/data` | Base SQLite |
| `AUTH_USER` / `AUTH_PASSWORD` | vide | Basic auth optionnelle |
| `SCAN_INTERVAL` | vide | Ex. `24h`, vide = manuel |
| `LOG_LEVEL` | `info` | Niveau de log |

L'outil peut déclencher des téléchargements : sans authentification, afficher un avertissement au démarrage. Protéger les routes `POST` contre le CSRF (vérification de l'origine). Exposer `GET /healthz`.

## Commandes

À créer dans le `Makefile` et à garder à jour :

```
make dev      # backend + Vite avec proxy
make test     # go test -race ./... et tests frontend
make lint     # go vet, golangci-lint, svelte-check
make build    # frontend puis binaire
make docker   # image locale
```

## Conventions

- Code et identifiants en anglais, textes d'interface et README en français.
- `context.Context` en premier paramètre de toute I/O. Erreurs enrichies avec `%w`.
- Dates stockées en UTC, affichées dans le fuseau du navigateur. Tailles en octets jusqu'à l'affichage.
- Tests en table pour `audit` et `history`. Chaque règle couvre : déclenchée, non déclenchée, non évaluable.
- Un faux positif signalé devient d'abord un test, puis un correctif.
- Commits petits, au format Conventional Commits.

## Plan de livraison

S'arrêter à la fin de chaque phase, montrer le résultat et attendre validation.

1. **Socle** : config, client Radarr, SQLite, scan complet, tests sur fixtures.
2. **Analyse** : règles, historique, verdicts, API JSON.
3. **Interface de consultation** : tableau de bord, bibliothèque, fiche film.
4. **Retéléchargement** : recherche interactive, grab, recherche automatique, suivi.
5. **Finition** : réglages avec aperçu, exceptions, actions groupées, Docker, README.

Une phase est terminée quand `make lint test build` passe et que le comportement a été vérifié contre un faux serveur Radarr.

## Hors périmètre de la v1

Sonarr, multi-instance, comptes utilisateurs, analyse directe des fichiers avec ffprobe, notifications, téléchargement automatique, gestion du client torrent.

## En cas de doute

- Comportement Radarr incertain : lire l'OpenAPI ou le code source, ne pas supposer.
- Choix qui touche aux téléchargements ou aux fichiers : demander.
- Choix réversible (nommage, mise en page) : trancher et le signaler.