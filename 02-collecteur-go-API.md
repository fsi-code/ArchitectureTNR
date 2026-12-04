# Collecteur Go du serveur de build

## Mission pour l’IA de développement

Développer un seul collecteur sur le build Linux. Le build dispose déjà d’accès SSH aux environnements. L’orchestrateur décide quelles données copier et gère l’espace. Le collecteur inventorie puis transporte les entrées. Les comparaisons et la récupération des rapports s’exécutent sur le serveur de services.

## Contrat HTTP v1 proposé

Deux services exposent des routes distinctes. Le build héberge l’API de commande du collecteur. Le serveur de services héberge l’API interne de réservation et de réception des entrées. La page et Airflow appellent uniquement l’API publique de l’orchestrateur. Les URL de base internes et les identités de service sont configurées au déploiement. Utiliser HTTPS avec authentification interservices selon les conventions de la plateforme. Pour chaque appel, vérifier que l’identité est autorisée pour la collecte concernée.

### Routes à implémenter

Toutes les routes ci-dessous commencent par `/v1`. Les identifiants sont des chaînes opaques. L’orchestrateur crée un `collection_id` stable par tentative logique et persiste son association au `run_id` avant la soumission. Les corps sont JSON UTF-8 sauf le flux binaire indiqué. Les réponses 204 ont un corps vide.

| Serveur → appelé par | Méthode et route | Corps de requête | Réponse |
|---|---|---|---|
| Collecteur ← orchestrateur | `PUT /collections/{collection_id}` | Commande de collecte | 202 après enregistrement durable, avec état et en-tête Location vers le suivi. Rejeu identique : 200 avec état courant. Même ID, paramètres différents : 409. |
| Collecteur ← orchestrateur | `GET /collections/{collection_id}` | Aucun | 200 avec état, progression et erreur éventuelle. 404 si inconnu. |
| Orchestrateur ← collecteur | `PUT /ingestions/{collection_id}/manifest` | Inventaire complet des deux côtés | 201 au premier dépôt, 200 au rejeu identique, avec le plan courant. 409 si le manifeste enregistré diffère. |
| Orchestrateur ← collecteur | `GET /ingestions/{collection_id}/plan` | Aucun | 200 avec le plan courant et les empreintes restant à envoyer. Réévalue l’admission si le run attend de l’espace ou si la réservation expire. |
| Orchestrateur ← collecteur | `PUT /ingestions/{collection_id}/blobs/{sha256}` | Octets du fichier, Content-Type: application/octet-stream, Content-Length en octets, en-tête X-Reservation-Id | 201 après vérification et publication durable. 204 si déjà validé pour ce manifeste. 409 si réservation périmée ou transfert non autorisé. 422 si taille ou empreinte incorrecte. |
| Orchestrateur ← collecteur | `PUT /ingestions/{collection_id}/completion` | Objet JSON vide | 204 après vérification du manifeste complet et enregistrement durable de la fin de collecte. Même réponse au rejeu. 409 si des objets manquent. |

### Commande et suivi sur le build

Exemple de commande pour `PUT /v1/collections/col-42` :

```json
{"run_id":"run-42","reference_env":"Dev1","candidate_env":"Hom1","comparators":["CSV","CRE"]}
```

Tous les champs sont requis. Les environnements sont des entrées du catalogue. Les comparateurs forment un ensemble non vide parmi CSV, GBISML et CRE. L’ordre de cet ensemble n’affecte pas l’idempotence. Les chemins SSH et les destinations réseau sont résolus depuis la configuration du service.

Exemple de représentation renvoyée par PUT et GET :

```json
{"collection_id":"col-42","run_id":"run-42","state":"transferring","files_in_manifest":2,"unique_bytes":3,"reused_bytes":0,"confirmed_bytes":0,"remaining_bytes":3,"error":null}
```

États : `accepted`, `inventorying`, `waiting_for_space`, `transferring`, `completed`, `failed`. Avant la fin de l’inventaire, les compteurs inconnus valent null. Les octets sont comptés par empreinte distincte. `reused_bytes` correspond aux contenus déjà disponibles lors du premier plan, `confirmed_bytes` aux contenus supplémentaires validés depuis, `remaining_bytes` au solde. Un état terminal est consultable après redémarrage. L’orchestrateur interroge le suivi et répercute toute erreur terminale sur le run. Il réconcilie la fin avec son propre enregistrement de completion avant de préparer les vues.

### Inventaire, réservation et transfert sur le serveur de services

Exemple de manifeste où les deux côtés contiennent les trois octets UTF-8 de « abc » sous deux noms :

```json
{
  "run_id":"run-42",
  "reference":{"environment":"Dev1","files":[{"path":"positions.csv","size_bytes":3,"sha256":"ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"}]},
  "candidate":{"environment":"Hom1","files":[{"path":"positions_jour.csv","size_bytes":3,"sha256":"ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"}]}
}
```

Le service vérifie la correspondance avec le run et la paire commandée. Chaque chemin relatif est unique par côté. Rejeter chemins absolus, traversées, tailles négatives, SHA-256 hors format hexadécimal minuscule de 64 caractères et tailles incohérentes pour une même empreinte. Un dossier vide a une liste vide. Comparer les manifestes de manière indépendante de l’ordre des entrées.

Exemple de plan lorsque la réservation a abouti :

```json
{"state":"reserved","reservation_id":"res-17","expires_at":"2026-12-04T15:00:00Z","required_bytes":3,"available_bytes":1000,"shortfall_bytes":0,"missing":["ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"]}
```

En attente d’espace, retourner par exemple :

```json
{"state":"waiting_for_space","reservation_id":null,"expires_at":null,"required_bytes":100000000000,"available_bytes":60000000000,"shortfall_bytes":40000000000,"missing":[]}
```

`required_bytes` mesure les octets distincts encore requis. `available_bytes` est le budget admissible pour cette opération, marge et réservations des autres runs déduites. `shortfall_bytes` vaut au minimum zéro. En attente, la liste des transferts autorisés est vide. Sonder le plan avec temporisation et respecter Retry-After si fourni. Avec un plan réservé et une liste vide, appeler directement completion. Après completion, le plan retourne `state=completed`, sans réservation, avec zéro octet requis et une liste vide.

Pour l’exemple, le collecteur envoie une seule fois les octets « abc » sur la route blobs portant leur empreinte. Le service vérifie le flux avant publication atomique. Un flux interrompu reste temporaire. Après perte d’un acquittement ou expiration, relire le plan, utiliser la réservation courante et reprendre au niveau du fichier. La completion doit rester possible lorsque tous les contenus ont déjà été validés. En cas d’échec terminal, l’orchestrateur libère ou laisse expirer la réservation et conserve le diagnostic. Une nouvelle tentative avec un inventaire modifié reçoit un nouvel identifiant de collecte.

### Erreurs et tests de contrat

Format des erreurs HTTP et du champ error du suivi :

```json
{"code":"source_changed","message":"Le fichier a changé après inventaire.","retryable":false,"side":"reference","path":"positions.csv"}
```

Les champs side et path sont facultatifs. Une panne SSH après acceptation donne un état `failed` dans le suivi, accessible par HTTP 200. Pour les deux API : 400 pour JSON illisible, 401/403 pour identité absente ou non autorisée, 404 pour identifiant inconnu, 409 pour conflit d’état, 422 pour données invalides, 503 pour indisponibilité temporaire. Sur 409 de réservation, relire le plan. Sur 409 de completion, transférer les contenus encore manquants. Sur conflit de commande ou de manifeste, arrêter le rejeu automatique.

Tests à exécuter avec deux serveurs HTTP de test en Go : (1) commande rejouée, un seul inventaire ; (2) deux chemins identiques en contenu, un PUT binaire ; (3) quota insuffisant, aucun PUT binaire ; (4) réponse perdue après publication, plan vide puis completion ; (5) SHA-256 invalide, aucun objet publié ; (6) source SSH inaccessible, erreur terminale visible ; (7) deux runs concurrents, réservations compatibles avec la capacité réelle. L’activation de V: pour Test3/Test4 reste conditionnée à la vérification du flux de release.

## Étape 1 — Inventorier une paire sans copier ses fichiers

**Valeur.** L’équipe peut contrôler ce qui serait comparé sur Dev1 et Hom1.

- Définir un catalogue configuré associant chaque environnement à un hôte, un compte, des racines autorisées et des sélections par moteur. Découvrir les règles de sélection dans les comparateurs existants. Préserver les chemins dont les moteurs ont besoin pour signaler les fichiers absents.
- Pour chaque côté, sur fichiers finalisés, calculer le SHA-256 sur le serveur source via SSH, par exemple avec sha256sum disponible sur cet hôte. Renvoyer environnement, rôle, chemin relatif, taille en octets et empreinte. Préserver espaces et caractères spéciaux. Vérifier les clés d’hôte SSH. Éviter la construction de commandes à partir de chemins libres fournis par la page.
- Valider les chemins relatifs et appliquer une politique explicite pour les liens symboliques qui pourraient sortir des racines. Distinguer dossier vide, inaccessible et collecte interrompue.

**Acceptation.** Une paire comportant deux noms pour un contenu identique produit deux entrées de manifeste et une même empreinte. L’inventaire ne transfère aucun contenu de fichier vers le build.

## Étape 2 — Transférer seulement les empreintes autorisées

**Valeur.** Un premier ad hoc devient comparable. Un deuxième run identique ne retransfère aucun fichier.

- Contrat proposé : le collecteur reçoit run, paire et périmètre ; il soumet les deux manifestes. Le service répond « attente d’espace » ou délivre une réservation avec la liste des empreintes manquantes. Corréler chaque échange au run et à la réservation.
- Lire via SSH/SFTP et transmettre en flux au serveur de services avec une mémoire bornée. Éviter une copie intégrale sur le disque du build. Réutiliser une seule source si deux chemins ont la même empreinte.
- Le serveur de services vérifie taille et empreinte, publie le contenu puis acquitte la réception. Le collecteur annonce la fin après les acquittements. La décision de rendre les vues disponibles appartient à l’orchestrateur.

**Acceptation.** Après une modification d’un seul CSV, transférer uniquement le contenu manquant. Une autorisation refusée faute d’espace déclenche zéro transfert de données.

## Étape 3 — Reprendre après coupure et détecter une source instable

**Valeur.** Une panne réseau n’impose aucune nouvelle copie des contenus déjà validés.

- Conserver une corrélation stable pour l’opération. Après perte d’un acquittement, redemander les empreintes nécessaires. Reprendre au niveau du fichier, avec concurrence et tentatives bornées.
- Si une source disparaît ou change pendant la collecte, remonter une erreur explicite avec côté et chemin. Une nouvelle collecte nécessite un manifeste cohérent. Distinguer les octets transférés, réutilisés et restant à transmettre.
- Exposer à l’orchestrateur progression et résultat de collecte. Conserver les accès SSH sur le build.

**Acceptation.** Couper le flux en milieu de fichier puis rejouer la demande. Seuls les contenus encore manquants sont envoyés. Un contenu dont le SHA-256 a changé n’est jamais validé sous l’ancienne empreinte.

## Étape 4 — Étendre au parc et valider le circuit de release

**Valeur.** Le même collecteur couvre les paires ad hoc autorisées parmi Dev1, Dev2, Dev3, Hom1, Hom2, Hom3, Test1 et Test2.

- Valider les chemins, droits de lecture, disponibilité des commandes et mécanisme de fin de production pour chaque source.
- Campagnes : Test3 fournit toujours la référence et Test4 le candidat. Vérifier le processus de rassemblement sur V:. Si l’orchestrateur peut inventorier ce partage, conserver cette voie dans le service. Si le build doit assurer la collecte, utiliser son même protocole de manifeste et réservation.
- Documenter configuration minimale, exemple Dev1/Hom1, comportement si un côté est incomplet, et mesures de débit et de volume réellement transféré.

**Acceptation finale.** Démontrer le parcours sur deux environnements autorisés, puis un second run aux contenus identiques. Préciser le circuit Test3/Test4 réellement vérifié avant de l’activer.
