Horstreporter est un outil pour les radioamateurs. Son but est de rendre facilement explorables les conditions de propagation **actuelles** sur les bandes HF.  
C'est en pratique une interface alternative pour <a href="https://www.pskreporter.info" target="_blank">pskreporter</a>.  


## Pour commencer
1. Saisissez votre **Locator** (p. ex. JO32, FN31AB) dans le champ en haut. Vous pouvez aussi cliquer sur l'icône de marqueur pour détecter automatiquement votre position.
2. Cliquez sur **Go** (le bouton de lecture). HorstReporter se connecte au flux en direct et récupère les rapports FT8/FT4 récents où vous-même ou des stations de votre grille apparaissez comme émetteur ou récepteur. Il affiche aussi les spots RBN (CW/RTTY) et WSPR, que vous pouvez désactiver sous **Layers**.
3. Regardez la carte se remplir ! Les données se mettent à jour en temps réel tant que le flux est actif.

## Fonctions & commandes
* **Bandes :** Chaque bande de la liste a une case à cocher pour l'afficher ou la masquer. Cliquez sur l'étiquette colorée pour n'afficher que cette bande, puis cliquez à nouveau pour retrouver les autres. Le nombre à côté indique les rapports de la bande sur la période choisie, avec un petit graphique de l'activité récente.
* **Filtre de signal :** *CW workable* ou *SSB workable* masque les spots trop faibles pour un contact en CW ou en SSB, *All spots* affiche tout. Les seuils se règlent sous **Display**.
* **Projection :** Basculez entre *Mercator* (la carte du monde plate habituelle) et *Azimutale* (une vue en grand cercle centrée sur votre position — pratique pour lire les azimuts d'antenne et les distances).
* **Styles :** Choisissez comment visualiser les données :
    * *Grid :* Regroupe les spots en carrés Maidenhead. La couleur indique la bande dominante, l'opacité la force du signal.
    * *Active area :* Colore chaque région avec la bande la plus active à cet endroit. Des hachures diagonales montrent une deuxième bande presque aussi active. Les spots isolés apparaissent comme des points.

* **Réglages :** Sous la liste des bandes, deux boutons ouvrent chacun un petit panneau. **Layers** active les calques de la carte et les sources de spots (RBN, WSPR, étiquettes DXCC, couleurs des pays), et **Display** règle l'âge des spots, les seuils SNR, le lissage des zones, le zoom automatique et plus encore.
* Si vous ne voyez pas assez de données pour votre carré, activez **Adj. squares** sous **Display**, qui récupère aussi les données des 8 carrés voisins.

## Conditions
Le bouton **Conditions**, en haut à droite de la carte, ouvre un panneau pour votre locator, avec deux vues :

* **Now :** un résumé en haut donne une idée générale de l'intérêt d'allumer la radio. En dessous, chaque bande a une courte appréciation de son activité et son nombre de rapports comparé à la normale pour cette heure de la journée. Cliquez sur le nom d'une bande pour voir les chiffres derrière son appréciation. À côté se trouvent un petit graphique distance / SNR et une grille des régions du monde, qui montre où la bande est ouverte depuis votre zone. Une case vide peut indiquer *closed* (fermé : des stations sont actives des deux côtés, mais aucun rapport numérique ou CW ne les relie) ou *nobody there* (personne : aucune station n'y est entendue en ce moment). *Closed* ne dit rien sur la SSB. Une case sans explication reste vide. Cliquez sur une explication pour en savoir plus.
* **Typical :** les ouvertures habituelles selon l'heure de la journée. La liste en haut indique aussi la force de la bande aujourd'hui, si le trajet est ouvert maintenant et, sur certaines bandes, si une ouverture est probable ou douteuse aujourd'hui.

**Kp :** la ligne du haut montre l'indice magnétique planétaire actuel et celui des dernières 24 heures. À partir de Kp 5, il y a un orage magnétique et les liaisons lointaines peuvent disparaître. Les barres plus pâles sont des valeurs provisoires.

Un sélecteur de période fixe la durée prise en compte par les appréciations et les graphiques (15 min, 30 min ou 1 h), et le bouton **?** explique les appréciations.

Cliquez sur une case de région avec des rapports pour n'afficher sur la carte que cette bande et cette région. Cliquez à nouveau sur la case, ou sur le bouton **Clear filter** de la carte, pour tout réafficher.

Quand le panneau est fermé, des **pastilles de bandes actives** sur la carte indiquent les bandes qui valent la peine d'être essayées maintenant. Cliquez sur l'une d'elles pour isoler cette bande.

## Interaction avec la carte
* Survolez les éléments colorés de la carte pour voir des statistiques détaillées (SNR min/max/moyen) et les meilleurs rapports de la zone.
* Double-cliquez sur la carte pour définir rapidement un nouveau locator cible et actualiser les données.  



## Origine
Réalisé par DL9ET (<a href="https://mastodon.radio/@dl9et" target="_blank">Mastodon anglais</a>, <a href="https://radiosocial.de/@dl9et" target="_blank">Mastodon allemand</a>, <a href="https://www.qrz.com/db/DL9ET" target="_blank"> sur QRZ</a>) pour ~~gratter une démangeaison~~ repérer des occasions de DX en SSB.


L'idée vient de DK3JF que j'observais explorer les ondes avec WSJT-X à Morokulien. J'ai d'abord bricolé quelque chose à partir du flux de notre SDR, ce qui était très utile, mais j'ai ensuite réalisé qu'on n'a pas besoin d'un SDR : le WSJT-X de l'OM d'à côté suffit largement. D'où l'approche actuelle : utiliser les données pskreporter de votre grille.

Si cette approche vous intéresse, jetez un œil à <a href="https://hf.dxview.org" target="_blank">https://hf.dxview.org</a>.

Comme tout en radioamateur, ceci est à considérer comme expérimental et peut imploser à tout moment. 95 % de ce projet a été créé avec Google Gemini. Contactez-moi pour tout retour ou demande.  
Plus d'informations sont peut-être disponibles sur mon blog : <a href="https://dl9et.darc.de/tags/horstreporter/" target="_blank">https://dl9et.darc.de/tags/horstreporter/</a>

Le dragon en peluche vert en bas de la barre latérale s'appelle « Horst-Kevin ». Il vous signale quand une bande s'ouvre. Cliquez sur lui pour ouvrir son panneau, où vous réglez son ton et sa langue (anglais ou allemand). Cochez « Desktop notifications » et il envoie aussi une notification de bureau tant que l'onglet horstreporter est en arrière-plan.

## Note d'implémentation
Au cœur du système, horstreporter s'abonne *une seule fois* au firehose de pskreporter et assure lui-même le fan-out / filtrage 1:n pour chaque client. C'est un choix délibéré pour ne pas surcharger les serveurs pskreporter. Horstreporter conserve aussi un court historique afin que les nouveaux clients n'aient pas à attendre l'arrivée des données via le flux d'événements. L'essentiel de la logique de visualisation et d'interaction se fait dans le navigateur, tandis que le scoring dérivé des conditions DX est calculé côté serveur et exposé via `/api/dx_conditions`.

Ce projet est open source sous licence Affero GPL.

Données de <a href="https://www.pskreporter.info" target="_blank">PSK Reporter</a> par Philip Gladstone. Spots en direct de <a href="http://mqtt.pskreporter.info/" target="_blank">mqtt.pskreporter.info</a> par Tom Fanning M0LTE.

Les noms de villes proviennent de <a href="https://www.geonames.org" target="_blank">GeoNames</a>, licence <a href="https://creativecommons.org/licenses/by/4.0/" target="_blank">CC BY 4.0</a>. La liste est abrégée et convertie.

L'indice magnétique Kp provient du <a href="https://kp.gfz.de/" target="_blank">GFZ Potsdam</a>, licence <a href="https://creativecommons.org/licenses/by/4.0/" target="_blank">CC BY 4.0</a>.

Les prévisions utilisent <a href="https://github.com/WU6P/VOA" target="_blank">VOA</a> de Nianfeng Li WU6P (licence MIT), un portage en JavaScript de VOACAP de NTIA/ITS. Le nombre effectif de taches solaires du jour provient de <a href="https://prop.kc2g.com/" target="_blank">KC2G</a>, à partir des ionosondes du réseau <a href="https://giro.uml.edu/" target="_blank">GIRO</a>, et celui du mois de <a href="https://www.swpc.noaa.gov/products/predicted-sunspot-number-and-radio-flux" target="_blank">NOAA SWPC</a>.

## Mentions légales et confidentialité

Ingomar Otter DL9ET, Vortlager Damm 6, Lengerich, Allemagne

Le serveur horstreporter.kgbvax.net ne traite aucune donnée personnelle au sens du RGPD. Les préférences de l'utilisateur sont mémorisées dans son navigateur via le « local storage ».  
