# radarr-audit

Interface web auto-hébergée qui audite une bibliothèque Radarr. Pour chaque film, elle répond à trois questions :

1. A-t-il déjà été retéléchargé, quand, et avec quel gain ?
2. Mérite-t-il d'être retéléchargé, et pourquoi ?
3. Est-il bon tel quel ?

Un film à remplacer peut être retéléchargé depuis l'outil, via Radarr.

> Projet en cours de développement, nom provisoire. Seule l'API v3 de Radarr est prise en charge.

## Ce que l'outil fait, et ne fait pas

- Un **scan** ne fait que lire Radarr. Il n'interroge jamais les indexeurs.
- **Rien n'est téléchargé sans un clic** de votre part. Un scan planifié ne télécharge rien.
- Il ne supprime **aucun fichier** : c'est Radarr qui remplace l'ancien, une fois le nouveau importé.
- Il ne modifie **ni les profils, ni les custom formats, ni les tags, ni les films** de Radarr.
- La clé API et les liens des trackers restent sur le serveur.

## Installation avec Docker

Il n'y a pas encore d'image publiée : elle se construit depuis les sources.

```sh
git clone https://github.com/Developpeur-du-dimanche/radarr-audit.git
cd radarr-audit
cp .env.example .env   # puis compléter RADARR_URL et RADARR_API_KEY
docker compose up -d --build
```

Ouvrir ensuite <http://localhost:8080> et cliquer sur **Lancer un scan**.

- `RADARR_URL` est l'adresse vue **depuis le conteneur** : `localhost` y désigne le conteneur lui-même. Si Radarr tourne dans un autre `compose.yaml`, placer les deux services sur le même réseau Docker, ou utiliser l'adresse IP de la machine.
- L'image tourne sans privilèges, avec l'utilisateur `65532`. Si vous remplacez le volume `data` par un dossier de la machine, donnez-lui les droits : `chown 65532:65532 mon-dossier`.

### Protéger l'accès

L'outil peut lancer des téléchargements : définir `AUTH_USER` et `AUTH_PASSWORD`, sinon toute personne ayant accès à l'adresse peut s'en servir. L'authentification est de type Basic, donc à placer derrière un proxy HTTPS si l'accès ne se limite pas au réseau local.

## Configuration

| Variable | Défaut | Rôle |
|---|---|---|
| `RADARR_URL` | obligatoire | Adresse interne de Radarr, sous-chemin accepté (`http://radarr:7878/radarr`) |
| `RADARR_API_KEY` | obligatoire | Clé API, ou `RADARR_API_KEY_FILE` pour la lire dans un fichier |
| `RADARR_PUBLIC_URL` | `RADARR_URL` | Adresse des liens ouverts par le navigateur |
| `LISTEN_ADDR` | `:8080` | Adresse d'écoute |
| `DATA_DIR` | `/data` | Dossier de la base SQLite |
| `AUTH_USER` et `AUTH_PASSWORD` | vide | Authentification, à définir ensemble |
| `SCAN_INTERVAL` | vide | Scan automatique, ex. `24h` (5 minutes au minimum). Vide : manuel |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` ou `error` |

`GET /healthz` répond sans authentification, pour la supervision.

## Comprendre les verdicts

| Verdict | Signification |
|---|---|
| À retélécharger | Au moins un défaut critique : CAM, fichier tronqué, pas de français, qualité refusée par le profil… |
| À améliorer | Au moins un avertissement : débit faible, codec obsolète, VFQ seule… |
| Bon tel quel | Aucun défaut notable, ou défauts que vous avez acceptés |
| Indéterminé | Radarr ne fournit pas assez d'informations pour conclure |
| Sans fichier | Film pas encore téléchargé, hors audit |

Chaque constat indique la valeur trouvée et la valeur attendue. Une information absente ne compte jamais comme un défaut.

La page **Réglages** permet de changer la sévérité des règles et les seuils. L'effet sur la bibliothèque s'affiche avant l'enregistrement. Les seuils de débit sont des ordres de grandeur, pas des normes.

**Films voulus en version originale** : choisir leur tag Radarr dans les réglages. Pour un cas isolé, ignorer le constat depuis la fiche du film. L'exception vaut pour le fichier actuel et disparaît s'il est remplacé.

## Retélécharger

- **Choisir une release**, depuis la fiche d'un film : l'outil compare chaque résultat au fichier actuel, puis demande confirmation. C'est la solution pour corriger un défaut que le profil Radarr ne voit pas.
- **Recherche automatique** : Radarr décide seul, selon son profil. Si le film le respecte déjà, il est normal que rien ne se passe.
- **Recherche groupée** : cocher jusqu'à 20 films dans la bibliothèque. Ils sont recherchés un par un, avec une pause réglable. La suite peut être annulée, et n'est pas reprise après un redémarrage.

Un téléchargement est réussi quand Radarr a **importé** le fichier. La page Téléchargements le suit jusque-là. Un import bloqué se règle dans Radarr.

## Limites connues

- Supprimer un film de Radarr efface aussi son historique : il apparaît alors avec une origine inconnue.
- La comparaison d'une release repose sur son nom. Elle n'est certaine qu'après l'import.
- Une seule instance de Radarr, pas de Sonarr.

## Développement

Prérequis : Go 1.27, Node 26, `make`, [golangci-lint](https://golangci-lint.run) et un compilateur C (pour `go test -race`).

```sh
make fake     # faux Radarr sur 127.0.0.1:7879, clé « fake-api-key »
make dev      # backend et Vite avec proxy (RADARR_URL, RADARR_API_KEY et DATA_DIR à définir)
make test
make lint
make build    # binaire dans bin/
make docker   # image radarr-audit:local
```

Les tests n'appellent jamais un vrai Radarr. Les règles du projet sont dans [CLAUDE.md](CLAUDE.md).
