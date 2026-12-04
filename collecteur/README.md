# Collecteur TNR du serveur de build

Module Go 1.20 ou ultérieur, bibliothèque standard uniquement. Le service inventorie les entrées par SSH puis envoie en flux les contenus demandés par l’orchestrateur. Le paquet contient le code du collecteur, le contrat HTTP et une suite de tests avec un orchestrateur simulé.

## Compiler hors ligne

Sur une machine Linux disposant de la chaîne Go, exécuter :

```sh
sh build-offline.sh
```

Le script désactive le proxy, la récupération de toolchain et CGO, teste le module puis produit `tnr-collecteur`. Aucun module à télécharger. Pour un build Linux d’une autre architecture, après les tests sur la machine de compilation, exécuter par exemple `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 GOPROXY=off GOTOOLCHAIN=local go build -trimpath -o tnr-collecteur-arm64 .`. Le serveur de build qui héberge le service peut recevoir le binaire compilé sans installer Go.

## Préparer le parc

- Build : client OpenSSH `ssh` dans PATH. Utiliser les alias de son fichier SSH, les clés du compte de service et un fichier known_hosts déjà renseigné. Le collecteur impose BatchMode et la vérification stricte des clés d’hôte.
- Sources Linux : Bash, GNU find, stat, realpath, sha256sum et cat. Les répertoires configurés doivent représenter des sorties finalisées et rester stables pendant la collecte. Les fichiers symboliques sont ignorés par find. Les arborescences sélectionnées doivent être des répertoires physiques. Utiliser des noms UTF-8.
- Le serveur de services implémente les quatre routes ingestion de CONTRAT.md. Il vérifie taille et SHA-256 avant acquittement, réserve l’espace et gère la publication atomique. Autoriser les communications internes entre les deux services et du build vers SSH sur les sources.
- Créer un répertoire d’état privé, accessible en écriture au compte du collecteur. Le service y garde commandes, manifestes, compteurs et états terminaux. Un verrou exclut un deuxième processus sur le même état. Prévoir la rétention des anciens JSON selon la durée de suivi voulue ; archiver les états terminaux hors ligne en coordination avec l’orchestrateur.
- Copier config.example.json en collecteur.json. Remplacer les hôtes, chemins, URL et périmètres par les valeurs réelles. Chaque périmètre liste des sous-répertoires de root ou « . » pour toute la racine. Les chemins transmis restent relatifs à root. Ajouter les autres environnements ad hoc au même catalogue. Le circuit de release via V: dépend du montage et de l’architecture validée.
- L’exemple écoute sur loopback pour une terminaison TLS par proxy local. Pour une écoute réseau directe, configurer listen, tls_cert et tls_key. Pour l’appel sortant, installer l’autorité interne dans le magasin de confiance du système ou définir SSL_CERT_FILE. HTTP clair n’est admis que sur loopback. Configurer deux jetons de service via TNR_COLLECTOR_TOKEN (entrant) et TNR_INGESTION_TOKEN (sortant) dans l’environnement du processus.

## Démarrer et vérifier

```sh
./tnr-collecteur -config collecteur.json
```

Exemple sur l’écoute locale de démonstration :

```sh
curl -i -X PUT http://127.0.0.1:8081/v1/collections/col-42 \
  -H "Authorization: Bearer ${TNR_COLLECTOR_TOKEN}" \
  -H 'Content-Type: application/json' \
  --data '{"run_id":"run-42","reference_env":"Dev1","candidate_env":"Hom1","comparators":["CSV","CRE"]}'
curl -H "Authorization: Bearer ${TNR_COLLECTOR_TOKEN}" \
  http://127.0.0.1:8081/v1/collections/col-42
```

## Fonctionnement

L’inventaire est persisté avant sa soumission. Les contenus manquants sont envoyés séquentiellement par collecte, avec une limite globale de collectes actives. Un run en attente d’espace libère son créneau entre deux sondages. Les tailles des fichiers n’imposent pas de tampon de même taille ; les manifestes, eux, tiennent en mémoire. L’état persistant est réécrit atomiquement à chaque acquittement, un choix simple adapté à des inventaires de taille modérée. Dimensionner le délai d’opération pour le plus gros transfert et l’inventaire le plus long.

J’ai isolé le verrouillage et la sauvegarde de l’état dans deux fichiers. Go sélectionne automatiquement state_linux.go ou state_windows.go selon la cible. La version Windows utilise un verrou natif, sans dépendance à télécharger.

Si tu compiles sur Windows pour déployer sur ton serveur de build Linux x86-64, voici la commande PowerShell à lancer dans le dossier contenant go.mod :

$env:GOOS = "linux"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"
$env:GOPROXY = "off"
$env:GOTOOLCHAIN = "local"
go build -o tnr-collecteur .

Si tu veux exécuter et tester le collecteur sur Windows, ouvre une nouvelle fenêtre PowerShell dans ce même dossier :
$env:GOPROXY = "off"
$env:GOTOOLCHAIN = "local"
go test ./...
go build -o tnr-collecteur.exe .

Pour l’exécution native, configure state_dir avec un chemin Windows accessible et vérifie que ssh.exe est dans le PATH. J’ai ajouté un test qui vérifie qu’un deuxième collecteur est refusé tant que le premier détient le verrou, puis accepté après sa fermeture. La compilation et ce test restent à confirmer sur ta machine : cet environnement ne dispose pas du compilateur Go.


Les états non terminaux sont relancés au démarrage. Après une coupure, le plan est relu et la reprise se fait au niveau fichier. Les conflits de réservation déclenchent un nouveau plan. Cinq erreurs transitoires consécutives conduisent à un état terminal consultable. La réponse indique si une nouvelle tentative logique avec un nouvel identifiant est appropriée. Les accès SSH et les jetons restent sur le build.
