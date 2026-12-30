# Mit echten Geräten erproben

*[English](testing.md)*

Entwickelt wurde das Add-on mit nachgebildeten Geräten und einem echten Taster. Jedes echte Gerät, das jemand anschließt, sagt also etwas Neues, **auch wenn alles geht**.

## Was am meisten hilft

- Aktoren, die sich bedienen lassen: von Eltako FSR61NP, FSB61NP, FSR71NP und die Baureihe 14 hinter einem FAM14; von PEHA 451 und 452; jeder Schalt-, Dimm- oder Rollladenaktor mit einem D2-Profil
- Heizkörperventile: Kieback&Peter MD15, Thermokon SAB05 und SAB+, Micropelt MVA, HORA SmartDrive MX und Eltako TF-FKS
- Geräte, die verschlüsseln, etwa Taster mit EnOceans PTM 215 oder der Sensor STM 550
- Sensoren jeder Art, am besten mit Anzeige oder einem zweiten Gerät zum Vergleichen
- Andere Gateways als der EUL32: USB 300, FAM-USB 515 und Multigateway von PioTek und andere mit einem TCM 310 oder TCM 515
- Viele Geräte zugleich und Häuser mit HomeMatic oder MAX! auf derselben Frequenz

Bitte nichts nehmen, was Schaden anrichten kann, wenn es das Falsche tut: eine Heizung, auf die niemand aufpasst, ein Tor, eine Markise bei Wind.

## Was zu probieren ist

Ein Gerät nach dem anderen.

1. **Hinzufügen.** Welcher Weg der [Anleitung](anleitung.md#3-geräte-hinzufügen) hat geklappt, und beim wievielten Mal?
2. **Aus openccu-lite bedienen**, zehnmal, mit ein paar Sekunden dazwischen. Hat es jedes Mal gehorcht? Stimmte danach der Zustand?
3. **Von Hand bedienen**, zehnmal. Hat openccu-lite es gezeigt?
4. **Rollläden:** ganz hinauf und hinunter, dann auf 50 %, 20 % und 80 %, und einmal unterwegs anhalten. Steht er dort, wo die Seite es sagt?
5. **Heizkörperventile:** ein Sollwert deutlich über und einer deutlich unter der Raumtemperatur. Geht es auf und zu, und wie lange dauert das?
6. **Sensoren:** Werte vergleichen. Ist das Gerät nach ein paar Stunden noch erreichbar?
7. **Ohne Strom:** Einen Aktor vom Netz trennen und zweimal bedienen. `UNREACH` sollte bei einem D2-Profil nach rund sechs Sekunden dastehen, bei anderen nach dem zweiten Befehl. Hat er wieder Strom, sollte es verschwinden: bei einem D2-Profil binnen einer Viertelstunde, bei anderen, sobald er etwas meldet.
8. **openccu-lite neu starten.** Ist alles wie vorher?

## Was zu melden ist

Gleich nach einem Versuch, solange noch klar ist, was geschah: als Administrator auf der Einstellungsseite „If something does not work“ öffnen. Dort aufschreiben, was ging und was nicht, gern auf Deutsch, das Gerät auswählen, Hersteller und Modell eintragen und „Send the report to busware.de“ drücken. **Bitte auch, wenn alles geht.** Wer eine Antwort möchte, schreibt dazu, wo wir ihn erreichen.

Wer lieber will, dass andere mitlesen, öffnet ein [Issue](https://github.com/tostmann/iface-eul32/issues/new/choose). Das Formular dort fragt nach demselben und nimmt den Bericht als Datei.

Nummern, Namen und Adressen sind im Bericht durch Zahlen ersetzt, Schlüssel fehlen. Was bleibt: das erste Byte jeder Nummer, welche Arten von Geräten es gibt und was sie wann gesendet haben, etwa dass eine Tür aufging. „Show the report“ zeigt ihn vorher. [Mehr zum Bericht](anleitung.md#der-bericht)
