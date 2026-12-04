# Collecteur Go du serveur de build

## Mission pour l’IA de développement

Développer un seul collecteur sur le build Linux. Le build dispose déjà d’accès SSH aux environnements. L’orchestrateur décide quelles données copier et gère l’espace. Le collecteur inventorie puis transporte les entrées. Les comparaisons et la récupération des rapports s’exécutent sur le serveur de services.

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
