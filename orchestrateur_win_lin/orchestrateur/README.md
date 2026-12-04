# Calypso · Orchestrateur TNR

Service Linux en Go 1.22+ et interface HTML/CSS/JavaScript embarquée avec embed. Aucun module tiers, CDN, paquet npm ou service Internet. Le livrable contient les sources. L’orchestrateur, le collecteur du build et les trois moteurs sont des processus distincts.

## Démarrer

1. Sur une machine Linux équipée du compilateur Go, exécuter `sh build-offline.sh`. Le script lance les tests, go vet et la compilation hors ligne.
2. Copier le binaire et config.example.json vers le serveur de services. Renommer ce dernier en config.json. Renseigner les URL internes et le volume de données dédié. La marge par défaut de l’exemple est de 5 Gio.
3. Définir les secrets TNR_WEB_PASSWORD (utilisateur Web défini par User), TNR_API_TOKEN (Airflow), TNR_COLLECTOR_TOKEN (commande du build), TNR_INGESTION_TOKEN (appels du build vers le service). TNR_ENGINE_TOKEN est facultatif selon le moteur. Fournir ces valeurs via l’environnement du service.
4. Lancer `./calypso-tnr -config config.json`. Ouvrir http://127.0.0.1:8090 en local. Pour les équipes et le build, publier cette écoute derrière le reverse proxy HTTPS interne. Adapter la limite et la temporisation du proxy aux fichiers les plus volumineux. Le proxy doit permettre le streaming des PUT binaires.
5. Le collecteur doit pointer sa configuration Orchestrator vers cette adresse. Pour Test3/Test4, configurer leurs racines de collecte ; si V: est confirmé, monter le partage sur l’hôte de lecture et pointer vers les deux répertoires finalisés. Cette livraison utilise le circuit du collecteur pour toutes les paires.

## Composants et modèle

| Fichier | Responsabilité |
|---|---|
| model.go | Demande normalisée, campagnes et itérations avec identifiants stables, runs, tâches, manifeste et statut agrégé |
| api.go | API publique, validation, authentification, ressources Web |
| store.go | État persistant mono-instance, verrou Linux et publication atomique d’un snapshot JSON |
| ingestion.go | Manifeste, réservation, publication SHA-256, vues par liens physiques et purge |
| workers.go | Commande du collecteur, trois files FIFO, réconciliation des exécutions et lecture du rapport |
| web/ | Vue responsive, recherche, création de run, suivi des tâches, rapports et liens vers les interfaces natives |

Une campagne est identifiée dans l’interface par son nom. Une itération est identifiée par son nom au sein de la campagne. Chaque nouvelle soumission obtient un run et de nouveaux task-id ; la reprise des paramètres d’un ancien run préremplit le formulaire. Le moteur reçoit les identifiants techniques persistés de la campagne et de l’itération. Le séquencement agit dans le run. Les trois créneaux moteurs s’appliquent à l’ensemble du parc.

## API pour Airflow

Envoyer un Bearer TNR_API_TOKEN et une Idempotency-Key stable par tentative logique. Rejeu du même contenu : 200 et le run existant. Une clé réutilisée avec une autre demande donne 409. Première soumission : 202, identifiant et Location.

```sh
curl -X POST "$TNR_URL/v1/runs" \
 -H "Authorization: Bearer $TNR_API_TOKEN" -H 'Content-Type: application/json' \
 -H 'Idempotency-Key: release-42-iteration-03-run-1' \
 -d '{"mode":"release","campaign":"Release 42","iteration":"03","label":"RC2"}'
```

En ad hoc, utiliser par exemple `{"mode":"adhoc","reference_env":"Dev1","candidate_env":"Hom1","comparators":["CSV","CRE"],"label":"Contrôle comptable","sequential":false}`.

| Route publique | Usage |
|---|---|
| GET /v1/catalog | Environnements disponibles, moteurs et liens natifs configurés |
| POST /v1/runs | Soumettre une comparaison |
| GET /v1/runs | Historique, récent en premier |
| GET /v1/runs/{id} | Progrès global, tâches, verdict et erreur éventuelle |
| GET /v1/reports/{task_id} | Rapport JSON détaillé archivé |
| DELETE /v1/runs/{id}/inputs | Purger les entrées d’un run terminé ; conserver son historique et ses rapports |

États globaux : collecting, waiting_for_space, queued, processing, completed, failed. Un verdict avec écarts peut correspondre à un run completed. Les erreurs techniques apparaissent sur la tâche concernée. Airflow peut consulter chaque rapport disponible indépendamment du statut global.

## Intégration des moteurs à vérifier dans les dépôts

Le fichier workers.go implémente un contrat commun proposé pour CSV, GBISML et CRE. Les routes natives des moteurs ne sont pas connues à partir des captures. Au raccordement, adapter cette frontière ou exposer ces deux routes dans chaque service moteur.

- GET /v1/tasks/{task_id} retourne 404 si inconnu, sinon 200 avec l’état de la tâche.
- PUT /v1/tasks/{task_id} soumet de manière idempotente. Corps JSON avec task_id, run_id, campaign_id, iteration_id, prod_dir et release_dir. Répondre par 200/202 avec l’état. Le même ID doit retrouver la tâche, même après redémarrage du moteur.
- Exemple en cours : `{"state":"running","message":"34 fichiers traités"}`.
- Exemple terminé : `{"state":"completed","verdict":"écarts","report":{"differences":[{"file":"positions.csv","count":2}]}}`. En erreur : `{"state":"failed","message":"Entrée illisible"}`. Le rapport détaillé JSON est conservé dans reports/. La réponse moteur est bornée à 8 Mio ; adapter le transport pour les rapports plus gros.
- Le moteur peut appeler son point d’entrée historique `compare -prod-dir DIR -release-dir DIR -campaign-id ID -iteration-id ID -task-id ID -progress-interval 1s -summary FILE`. Employer un répertoire de résultats distinct par tâche. Pour l’ad hoc, omettre les identifiants de campagne et d’itération vides. Les moteurs doivent voir le même chemin absolu vers les vues que l’orchestrateur, en lecture seule. Définir les droits ou les montages avec le compte réel de chaque service.
- Après une réponse perdue, l’orchestrateur recherche le task-id avant toute nouvelle soumission. Une erreur de communication laisse le créneau occupé. Une erreur 422 à la soumission est terminale. Le contrat impose que 404 signifie « inconnu » de façon fiable.

## Intégration avec le collecteur livré

L’orchestrateur utilise le run_id comme collection_id. GET puis PUT /v1/collections/{id} sur le build. Le collecteur renvoie ses entrées directement sur les quatre routes du serveur de services décrites dans CONTRAT-collecteur.md. Les deux fichiers d’un manifeste peuvent partager un même SHA-256, même de noms différents.

Les opérations de stockage sont sérialisées pour garder une comptabilité prudente et éviter la publication concurrente d’objets incomplets. Une réservation dure 30 minutes et se renouvelle via le plan. Les transferts sont lus en flux. Les entrées actives et les manifestes des autres runs restent protégés lors de la purge. Les imports de données sont limités à 32 Mio de JSON par manifeste. Une tâche devient éligible après la matérialisation des deux vues. La marge doit couvrir les rapports et les écritures temporaires.

## Exploitation et périmètre

- Déployer une seule instance sur un volume Linux supportant flock, fsync, renommage atomique et liens physiques. Le volume des métadonnées et le nombre de tâches doivent rester compatibles avec le stockage JSON en mémoire et sa réécriture à chaque changement. Sauvegarder l’ensemble du volume de façon cohérente.
- Pour la purge automatique des entrées, définir AdHocRetentionDays et ReleaseRetentionDays (entiers en jours). Zéro laisse la purge manuelle. L’âge commence à la fin du run. Les rapports et les métadonnées sont conservés. Une purge conserve un objet référencé par un autre run.
- Le journal des runs est conservé pour l’audit. Le format store.json du prototype et ses routes /api/campaigns ne sont pas importés ; utiliser un nouveau répertoire Data. La nouvelle API crée les campagnes et itérations lors de la soumission.
- Si le collecteur reste inaccessible, le run reste en collecte avec un diagnostic. Pour un moteur en état incertain, rétablir son API de suivi avant de libérer le créneau. Vérifier les URL, la visibilité des chemins et le format du rapport avec un run connu avant la première campagne.

## Windows natif

Avec Go 1.22 ou ultérieur, utiliser PowerShell dans le dossier go.mod :

```powershell
$env:GOOS = "windows"
$env:GOPROXY = "off"
$env:GOTOOLCHAIN = "local"
go test ./...
go build -trimpath -o calypso-tnr.exe .
```

Utiliser un volume NTFS local pour Data (par exemple C:/Calypso/data), avec objets, temporaires et vues sur le même volume pour les liens physiques. Accorder la modification au compte de l’orchestrateur et la lecture aux comptes des moteurs via les ACL. Les moteurs doivent pouvoir ouvrir les chemins transmis dans prod_dir et release_dir ; un moteur sur un hôte Linux distinct nécessite un montage partagé et une correspondance des chemins. Le verrou utilise une ouverture Win32 exclusive. Le budget disque prend en compte l’espace disponible pour le compte du service. Les snapshots sont remplacés avec MoveFileExW et WRITE_THROUGH.
