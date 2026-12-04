# Comparateur GBISML — prérequis d’intégration

## Mandat pour l’IA de développement

Auditer le binaire Go GBISML, son API asynchrone et son écran existant. Pour chaque prérequis ci-dessous, noter « présent », « partiel » ou « manquant », avec le fichier ou le test qui le démontre. Implémenter les éléments manquants dans le moteur ou son adaptateur serveur. Préserver les règles de comparaison, les options historiques et les appels autonomes. Un seul service GBISML tourne sur le serveur de services. L’orchestrateur possède la file GBISML.

## Étape 1 — Rejouer une comparaison historique en CLI

**Valeur.** Un run manuel fournit une référence de comportement avant l’intégration.

```text
<binaire> compare -prod-dir DIR -release-dir DIR [options]
```

Remplacer le marqueur par le véritable exécutable GBISML. Le côté REF, y compris Dev1 ou Test3, est transmis à `-prod-dir`. Le candidat, y compris Hom1 ou Test4, est transmis à `-release-dir`. Les deux arborescences sont en lecture seule. Prévoir un répertoire de sortie indépendant par tâche.

Choisir dans le dépôt un couple de fichiers GBISML reconnu par le parseur. Modifier un élément réellement comparé et vérifier que le détail identifie le même écart que l’écran historique. Documenter les normalisations déjà appliquées.

**Acceptation.** Exécuter un jeu identique, un jeu avec écart et un cas d’entrée inaccessible. Capturer les résultats actuels et les codes de sortie. Distinguer une erreur technique d’une comparaison terminée avec écarts. Conserver les codes documentés des appelants existants.

## Étape 2 — Vérifier et compléter le contrat d’appel

**Valeur.** Chaque comparaison peut être rattachée à son run et produire un résumé exploitable par machine.

| Option | Prérequis à vérifier ou implémenter |
|---|---|
| `-campaign-id string` | Identifiant de campagne fourni par l’orchestrateur. Peut être absent en ad hoc ou en usage autonome. |
| `-iteration-id string` | Identifiant d’itération fourni, conservé tel quel et présent dans le résultat si renseigné. |
| `-task-id string` | Identifiant stable de la tâche de comparaison, propagé dans le suivi et le résultat. |
| `-progress-interval duration` | Intervalle d’affichage de la progression. Valeur par défaut **1s**. Accepter une durée valide telle que `250ms` ou `2s`. Documenter le comportement pour zéro et rejeter les valeurs invalides. |
| `-summary string` | Sortie du résumé JSON. Convention proposée à vérifier dans le dépôt : la valeur est un chemin de fichier. Documenter le comportement si l’option est omise. |

Exemple de campagne à reproduire dans un espace temporaire :

```text
<binaire> compare -prod-dir /tnr/runs/r42/ref -release-dir /tnr/runs/r42/candidat -campaign-id rel42 -iteration-id i2 -task-id t-gbisml-42 -progress-interval 1s -summary /tnr/tasks/t-gbisml-42/summary.json
```

**Acceptation.** Vérifier l’aide CLI et l’exécution réelle, une fois avec toutes les options et une fois en ad hoc sans campagne ni itération. Exécuter aussi l’invocation historique sans option supplémentaire.

## Étape 3 — Publier progression, résumé et rapport détaillé

**Valeur.** La page de campagne peut afficher le progrès puis expliquer les écarts.

- Réutiliser le format JSON existant quand il existe. Si un contrat commun manque, convenir avec l’orchestrateur d’une projection versionnée contenant identifiants, moteur, état technique, verdict, compteurs disponibles et référence du rapport détaillé. Proposition minimale de verdict : `identique`, `écarts` ou `indéterminé` sur erreur.
- Produire le résumé final par écriture temporaire puis renommage sur le même système de fichiers. Signaler les erreurs d’écriture. Séparer progression et JSON final. Exposer la progression structurée déjà connue du moteur via son API, sans dépendre de l’analyse de texte affiché en console.
- Conserver le rapport détaillé aujourd’hui utilisé par la page GBISML. L’orchestrateur le récupère par l’API du moteur. Spécifier comment le récupérer avant expiration, y compris après avoir quitté la page.

**Acceptation.** Un jeu avec écarts produit un JSON final lisible et un rapport dont le détail correspond à l’écran historique. Une panne de lecture ou d’écriture produit un état technique explicite. Une tâche courte peut se terminer avant le premier affichage périodique.

## Étape 4 — Raccorder l’API asynchrone à la file centrale

**Valeur.** Un timeout, un rafraîchissement du navigateur ou un retry Airflow ne déclenche pas une seconde exécution de la même tâche.

- Cartographier les opérations existantes : soumettre, suivre par identifiant, récupérer résumé et détail. Documenter les routes réelles, charges utiles, états terminaux et erreurs. Utiliser le même moteur métier depuis CLI et API.
- Permettre à l’orchestrateur de fournir `task-id` et de retrouver la tâche par cet identifiant. Deux soumissions identiques avec le même identifiant retrouvent la première exécution. Des paramètres différents sous ce même identifiant produisent un conflit explicite.
- L’orchestrateur possède le créneau. Si une exécution autonome mobilise le moteur, signaler son indisponibilité à la soumission. Les écrans intégrés utilisent la file centrale. Après redémarrage, exposer l’état réel ou interrompu des tâches connues.
- Livrer une courte fiche de compatibilité CLI/API et un test de bout en bout avec deux répertoires en lecture seule.

**Acceptation finale.** Simuler la perte de la réponse à la première soumission. L’orchestrateur retrouve la tâche GBISML, suit une seule exécution et ouvre son rapport détaillé. Une seconde tâche a son propre dossier de sortie.
