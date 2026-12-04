# Orchestrateur TNR en Go

## Mission pour l’IA de développement

Livrer un service central Linux avec API asynchrone, page web sans logique métier et base persistante. Commencer par inventorier le dépôt, les trois API existantes et leurs formats de rapport. Pour chaque étape, fournir une démonstration reproductible, les tests du comportement ajouté et les décisions d’intégration. Les routes et états ci-dessous constituent un contrat proposé à adapter aux conventions du dépôt.

## Étape 1 — Comparer de bout en bout et lire le premier rapport

**Valeur.** Un utilisateur quitte la page pendant une comparaison CSV puis retrouve son rapport.

- Partir de deux répertoires déjà prêts sur le serveur de services. Persister un run et une tâche. Soumettre la tâche à l’API asynchrone existante du moteur CSV. Conserver son identifiant externe.
- Proposer `POST /runs` (202, identifiant et URL de suivi), `GET /runs/{id}` et une ressource de rapport par tâche. Le navigateur et Airflow utilisent la même API. Le serveur récupère le rapport détaillé via l’API du moteur.
- Distinguer état d’exécution, présence d’écarts et erreur technique. Réutiliser les données de rapport déjà visibles dans l’écran du comparateur.

**Acceptation.** Un jeu connu avec écart produit une tâche terminée, un écart consultable et un lien de suivi qui fonctionne après fermeture de la page.

## Étape 2 — Lancer une campagne ou une sélection ad hoc

**Valeur.** Une seule demande déclenche le bon périmètre et permet un suivi par moteur.

- Campagne de release : Test3 = référence, Test4 = candidat. Conserver nom, identifiant de campagne, itération et label. Créer une tâche par moteur CSV, GBISML et CRE.
- Ad hoc : choisir deux environnements autorisés, leurs rôles et un sous-ensemble des moteurs. Rendre la politique des paires configurable. Dev1/Hom1 et Dev2/Hom2 sont des exemples. Le catalogue comprend aussi Dev3, Hom3, Test1 et Test2.
- Prévoir un identifiant de run propre, distinct des identifiants de campagne, d’itération et de tâche. En ad hoc, utiliser une tâche unique par moteur et omettre les métadonnées de campagne absentes.
- Gérer trois files persistantes dans l’orchestrateur, avec un créneau initial par moteur. Faire passer les lancements des écrans historiques par ces files. Rendre visible chaque rapport dès sa disponibilité.

**Acceptation.** Une campagne occupe CSV. Un ad hoc Dev1/Hom1 demandant CSV et CRE attend pour CSV et commence CRE dès sa libération. Une panne CRE laisse le rapport CSV consultable.

## Étape 3 — Gérer les retries Airflow et les redémarrages

**Valeur.** Une demande rejouée ou une réponse réseau perdue conserve une seule exécution logique.

- Accepter une clé d’idempotence à la soumission. Même clé et même demande : retourner le run existant. Même clé et contenu différent : signaler un conflit.
- Réserver un créneau de façon atomique, persister le task-id avant l’appel moteur. Après une réponse perdue, retrouver la tâche par cet identifiant. En cas d’état inconnu, conserver le créneau jusqu’à réconciliation. Documenter les états terminaux de chaque moteur.
- Exposer l’avancement à Airflow et à la page depuis la base. Distinguer attente de fichiers, attente d’espace, attente moteur, en cours et fin. Documenter la règle de statut global d’un run partiellement réussi.

**Acceptation.** Relancer le service entre l’acceptation d’une tâche par le moteur et l’enregistrement de sa réponse. Retrouver la même tâche et ne lancer aucune comparaison supplémentaire.

## Étape 4 — Collecter uniquement les contenus manquants

**Valeur.** Une équipe choisit les environnements, sans sélectionner manuellement des fichiers.

- Déclencher le collecteur Go du build sur des fichiers finalisés. Recevoir un inventaire complet par côté : environnement, chemin relatif, taille et SHA-256. Pour Test3/Test4, vérifier d’abord le circuit de collecte sur V:. Si confirmé, appliquer le même inventaire aux dossiers REF et RELEASE.
- Calculer la taille des empreintes distinctes absentes sur le volume TNR dédié. Réserver atomiquement avant transfert en intégrant les autres réservations et une marge pour rapports et temporaires. Retourner au collecteur une autorisation de transfert liée au run et une liste de contenus manquants.
- Recevoir les flux dans des fichiers temporaires, vérifier taille et SHA-256 puis publier atomiquement les contenus immuables. Gérer deux arrivées concurrentes du même contenu. Nettoyer les transferts abandonnés et libérer les réservations après réconciliation.
- Persister le manifeste de chaque côté. Construire les vues par liens physiques sur le même système de fichiers ; monter ou exposer ces vues en lecture seule aux moteurs. Transmettre REF dans -prod-dir et CANDIDAT dans -release-dir. Conserver les sorties à part.
- Ne rendre les tâches exécutables qu’une fois les deux vues validées. En attente d’espace, exposer besoin, disponible et manque. Borner également la consommation effective des temporaires et résultats.

**Acceptation.** Un renommage conserve les deux noms historiques sans dupliquer les octets. Pour 100 Go nouveaux et 60 Go disponibles, le run signale 40 Go manquants avant tout transfert. Une source modifiée entre inventaire et copie ne peut pas être publiée sous l’ancienne empreinte.

## Étape 5 — Conserver les rapports et libérer l’espace

**Valeur.** Les rapports restent consultables après expiration des entrées.

- Configurer séparément la conservation des références de release, candidats, entrées ad hoc et rapports. Prendre en compte le besoin de rejeu exact.
- Lors d’une purge, supprimer les liens du run puis les objets sans référence. Protéger les lectures, transferts et publications actifs. Afficher l’espace physique réellement récupéré.
- Exposer le détail de chaque rapport via l’orchestrateur, avec la provenance des entrées, la version du moteur si disponible et l’état de disponibilité des fichiers pour rejeu.

**Acceptation finale.** Deux itérations partagent Test3. Purger la première conserve la référence utilisée par la seconde et les rapports prévus par la politique de rétention.
