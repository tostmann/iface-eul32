# Anleitung

*[English](guide.md)*

1. [Installation](#1-installation)
2. [Das Gateway](#2-das-gateway)
3. [Geräte hinzufügen](#3-geräte-hinzufügen)
4. [Name, Raum, Bedienung](#4-name-raum-bedienung)
5. [Was die Geräte zeigen](#5-was-die-geräte-zeigen)
6. [Einstellungen](#6-einstellungen)
7. [Ein Gerät oder das Gateway tauschen](#7-ein-gerät-oder-das-gateway-tauschen)
8. [Sicherung, Update, Entfernen](#8-sicherung-update-entfernen)
9. [Wenn etwas nicht geht](#9-wenn-etwas-nicht-geht)
10. [Grenzen](#10-grenzen)

Worte von openccu-lite stehen hier *schräg*, Worte von der Einstellungsseite des Add-ons „in Anführungszeichen“; diese Seite ist englisch. Die Bilder zeigen openccu-lite 3.0.3 und ein Haus mit nachgebildeten Geräten.

## 1. Installation

Nötig ist openccu-lite ab 3.0.0. Mit OpenCCU, RaspberryMatic oder der eigenen Firmware der CCU3 arbeitet das Add-on nicht. Installieren und einrichten kann nur ein Administrator.

1. Von der [Release-Seite](https://github.com/tostmann/iface-eul32/releases) das Paket für das System laden: `aarch64` für eine CCU3 und für einen Raspberry Pi 3 oder 4, `x86_64` für eine virtuelle Maschine, `armv7l` nur für Systeme mit 32 Bit. Nicht auspacken.
2. In openccu-lite *Zusatzsoftware* öffnen. Ganz unten, unter *Zusatzsoftware installieren*, die Datei auswählen und *Installieren* drücken.

   ![Ganz unten auf der Seite Zusatzsoftware: Die Datei ist ausgewählt, daneben ist der Knopf Installieren](img/de/install.png)

3. In der Liste oben EnOcean auswählen. Daneben steht, ob das Add-on läuft, und *Einstellungen* öffnet seine Einstellungsseite.

   ![EnOcean in der Liste, daneben „Läuft“, die Version und der Knopf Einstellungen](img/de/installed.png)

Auf der Einstellungsseite kommt zuerst das Gateway dran, dann kommen die Geräte. Ansehen darf sie jedes Konto.

## 2. Das Gateway

Das Add-on arbeitet mit EnOcean-Gateways für 868 MHz, die ESP3 sprechen, das serielle Protokoll der TCM-Module von EnOcean, mit 57600 Baud:

| Gateway | Wo es ist | Eintrag bei „Serial port or TCP address“ |
|---|---|---|
| **EUL32** mit „USB-serial emulation“ | an der Zentrale | sein Port, etwa `/dev/serial/by-id/usb-Espressif_USB_JTAG_serial_debug_unit_…-if00` |
| **EUL32** mit „EnOcean ↔ TCP Bridge“ | irgendwo im Netz | `tcp://`, seine Adresse und Port 2329, etwa `tcp://192.168.1.20:2329` |
| USB 300, FAM-USB 515 von PioTek und andere mit einem TCM 310 oder TCM 515 | an der Zentrale | sein Port, etwa `/dev/serial/by-id/usb-EnOcean_GmbH_EnOcean_USB_300_…-if00-port0` |
| Multigateway (MGW) von PioTek, eingestellt auf USB, wie es geliefert wird | an der Zentrale | sein Port |
| Multigateway (MGW) von PioTek, eingestellt auf LAN oder WLAN | irgendwo im Netz | `tcp://`, seine Adresse und Port 5100, etwa `tcp://192.168.1.20:5100` |

Die seriellen Ports, die sie findet, schlägt die Seite vor. Getestet mit: EUL32. Wer ein anderes nimmt, sagt uns bitte, [wie es geht](erproben.md). Gateways mit ESP2 passen nicht, etwa FGW14-USB und FAM-USB von Eltako. Der FAM-USB, den PioTek mit ESP3 verkauft hat, gehört nicht dazu.

**Ein neuer EUL32** hat keine Firmware und tut nichts. Eine Antenne für 868 MHz anschrauben (RP-SMA, liegt nicht bei), den Stick am Computer einstecken und [install.busware.de/EUL](https://install.busware.de/EUL/) in einem Browser öffnen, der serielle Ports bedienen kann, etwa Chrome oder Edge. Beide Firmwares, die oben stehen, gibt es dort.

Am besten steckt das Gateway an der Zentrale, wenn sein Funk die Geräte von dort erreicht. Übers Netz dauert alles etwas länger, beim EUL32 0,1 bis 0,2 Sekunden, ab und zu mehr. Heizkörperventile und Raumbediengeräte können so eine Antwort verpassen, und Rollläden, die nur Tasten kennen, halten ungenauer an.

Den Port oder die Adresse auf der Einstellungsseite unter „Gateway“ eintragen und „Save and connect“ drücken:

![Unter „Gateway“ steht im Feld „Serial port or TCP address“ tcp://192.168.1.20:2329, darunter ist der Knopf „Save and connect“](img/de/gateway.png)

Oben auf der Seite steht dann „Connected to …“ und mit welcher Nummer das Gateway sendet:

![Grün umrandet: „Connected to tcp://192.168.1.20:2329“ und „sends as FF:A1:B2:00“, darunter der Knopf „Start pairing for a minute“](img/de/connected.png)

Wer später ein anderes Gateway eintragen will, findet „Gateway“ unter den Geräten.

Ein serieller Port muss dem Add-on allein gehören. Im Netz bedient das Multigateway von PioTek nur ein Programm, der EUL32 bis zu vier zugleich. Der EUL32 fragt keines nach einem Passwort: Wer in Ihrem Netz ist, kann über ihn mithören und senden.

Ist das Gateway fünf Minuten weg, meldet openccu-lite das auf seiner Statusseite.

## 3. Geräte hinzufügen

EnOcean-Geräte lernen ein Gateway auf verschiedene Weise kennen:

| Gerät | Weg |
|---|---|
| Schalt-, Dimm- und Rollladenaktoren (D2-…), Heizkörperventile (A5-20-…), Raumbediengeräte, viele Sensoren | [Anlernen starten, Lerntaste drücken](#geräte-die-sich-vorstellen) |
| Taster, Fensterkontakte, Fenstergriffe, Kartenschalter | [Betätigen, dann aus der Liste hinzufügen](#geräte-die-nur-senden) |
| Eltako-Aktoren der Baureihen 61, 62, 71 und 14, Aktoren von PEHA und andere ohne eigenes Profil | [Hinzufügen, dann das Gateway einlernen](#aktoren-die-einen-sender-lernen) |
| Alles, was nur Taster oder Fensterkontakte lernt | [Das Add-on einen spielen lassen](#das-add-on-einen-taster-spielen-lassen) |
| Geräte, die verschlüsseln | [Dem Add-on den Schlüssel sagen](#geräte-die-verschlüsseln) |

### Geräte, die sich vorstellen

1. „Start pairing for a minute“ drücken.
2. Lerntaste des Geräts drücken oder tun, was seine Anleitung sagt.
3. Das Gerät erscheint unter „Pair a device“ mit Profil und Ergebnis. Braucht es eine Antwort des Gateways, hat es sie bekommen.

   ![Unter „Pair a device“ steht 05:A1:B2:11 mit dem Profil D2-01-0E und dem Ergebnis „Paired.“](img/de/paired.png)

4. „Stop pairing“ drücken oder warten, bis die Minute um ist. Das Gerät steht dann unter „Devices“ und heißt nach dem, was es ist; „Name“ ist schon offen: einen eigenen Namen eintragen, bei Bedarf auch für die Kanäle, und „Save“ drücken. Ein Kanal ohne eigenen Namen heißt wie das Gerät, bei mehreren Kanälen mit Nummer oder Taste dahinter.

   ![Unter „Devices“ ist bei einem Schalter mit Zähler „Name“ offen. In den Feldern „Name“ und „Channel 1, switch“ steht Stehlampe, darunter ist der Knopf „Save“](img/de/name.png)

Manche Geräte vergessen das Gateway, wenn man sie ein zweites Mal anlernt. Gehorcht es danach nicht mehr, noch einmal anlernen.

### Geräte, die nur senden

1. Taster drücken oder Fenster öffnen.
2. Seite neu laden. Das Gerät steht unter „Heard, not added yet“, mit Nummer und Signalstärke. Dort können auch Geräte der Nachbarn stehen.
3. Profil eintragen, etwa `F6-02-01` für einen Taster mit zwei Wippen, dazu einen Namen, dann „Add“.

   ![Unter „Heard, not added yet“ stehen ein Taster und ein Fensterkontakt, jeder mit Profil, Name und dem Knopf „Add“](img/de/heard.png)

Bei Tastern und Fensterkontakten schlägt die Seite ein Profil vor. Sonst steht es im Datenblatt. „What could it be?“ zeigt, was das letzte Telegramm in jedem Profil bedeutet.

### Aktoren, die einen Sender lernen

Diese Aktoren gehorchen jedem Sender, den sie gelernt haben, und die meisten sagen nicht, was sie sind.

1. Aktor am örtlichen Eingang oder an seiner Taste bedienen. Meldet er, was er tut, erscheint er unter „Heard, not added yet“.
2. Geräteart wählen, etwa `ELTAKO-SWITCH` oder `CENTRAL-BLIND` ([alle Arten](devices.md#actuators-without-a-profile-of-their-own-and-switches-the-add-on-plays), englisch). Für einen Aktor, der nie etwas meldet, „Add a device by its sender ID, or without one“ öffnen und die Nummer leer lassen.
3. Aktor nach seiner Anleitung in Lernbereitschaft setzen. In den Anleitungen von Eltako heißt das Gateway Controller oder GFVS.
4. Beim Gerät „Whom it obeys“ öffnen und **einmal** „Send the teach-in telegram“ drücken.

   ![Unter „Devices“ ist beim Deckenlicht „Whom it obeys“ geöffnet, darin der Knopf „Send the teach-in telegram“](img/de/learn.png)

5. Nachsehen, ob er meldet, was er tut. Ohne diese Bestätigungstelegramme weiß das Add-on nur, was es befohlen hat, nicht was geschehen ist. Bei FSR61NP und FSR71NP von Eltako sind sie ab Werk aus, und der Aktor sollte sie von selbst einschalten, wenn er einen Controller lernt. Steht auf der Seite trotzdem „It has never sent anything“, von Hand einschalten, wie es in seiner Anleitung steht.
6. Rollläden: unter „Settings“ eintragen, wie lange er ganz hinauf und ganz hinunter braucht. Daraus rechnet das Add-on seine Position.

Jedes Gerät bekommt eine eigene Nummer des Gateways. Deshalb sind mehrere Kanäle eines Aktors mehrere Geräte.

### Heizkörperventile

Anlernen wie andere Geräte, die sich vorstellen. Ein Ventil schläft fast immer und hört nur kurz zu, nachdem es sich gemeldet hat, alle paar Minuten. So lange dauert ein Auftrag; `ORDER_PENDING` sagt, dass er noch wartet.

Manche Ventile hören nur eine halbe Sekunde lang zu. Hängt das Gateway im Netz, kommt die Antwort ab und zu zu spät; das Ventil bekommt sie dann bei seiner nächsten Meldung.

Misst das Ventil den Raum nicht gut genug, unter „Thermometer“ einen Fühler auswählen, den das Add-on kennt. Andere Programme können die Raumtemperatur auch in `ROOM_TEMPERATURE` schreiben. Kann ein Ventil eine Temperatur nicht selbst halten, tut es das Add-on.

### Geräte, die verschlüsseln

Manche sagen ihren Schlüssel beim Anlernen, dann ist nichts weiter zu tun. Bei anderen steht er auf dem Etikett: unter „Heard, not added yet“ eintragen, wo die Seite meldet, dass das Gerät verschlüsselt. Ab seinem ersten verschlüsselten Telegramm zählt unter seiner Nummer nichts anderes mehr, auch nichts, was jemand aufgezeichnet hat und noch einmal sendet.

Das Add-on kann auch verschlüsseln, was es an Aktoren sendet, die einen Sender lernen, wenn der Aktor verschlüsselte Sensoren einlernen kann. Das steht beim Gerät unter „Encryption“.

### Das Add-on einen Taster spielen lassen

Unter „Add a device by its sender ID, or without one“ eine der Arten `VIRTUAL-…` wählen und die Nummer leer lassen: vier Tasten, ein Schalter mit einer Taste für ein und einer für aus, eine Taste, die gedrückt bleibt, ein Fensterkontakt oder ein Rollladen, der nur Tasten kennt. Dann das andere Gerät in Lernbereitschaft setzen und das neue in openccu-lite bedienen. Wer es gelernt hat, gehorcht ihm.

## 4. Name, Raum, Bedienung

Neue Geräte stehen in openccu-lite auf der Seite *Bedienung* unter *Nicht zugeordnete Kanäle*. Dorthin führt das Schildchen unten links. Der Stift daneben legt Räume an; ein neues openccu-lite hat noch keine.

Ein Gerät anklicken und in seiner Karte auf das Zahnrad drücken, oder das Gerät gut eine Sekunde gedrückt halten. Hier bekommt es seinen Raum und kommt zu den *Favoriten*:

<img src="img/de/assign.png" width="632" alt="Die Stehlampe mit Name und Anzeigename; angehakt sind „In meinen Favoriten“ und der Raum Wohnzimmer">

**Der Name** lässt sich jederzeit ändern: auf der Einstellungsseite beim Gerät „Name“ öffnen. Er gilt in ganz openccu-lite und für alle. Kanäle, die nach dem Gerät heißen, gehen mit, und jeder kann stattdessen einen eigenen Namen haben. Der *Anzeigename in der Bedienung* gilt nur dort und nur für das eigene Konto.

Danach sieht die Bedienung so aus:

![Favoriten mit sechs Geräten: Klima und Heizkörper im Bad mit Temperaturen, Stehlampe an mit 42 W, Deckenlicht an, Rollladen 60 % offen, Fenster offen](img/de/control.png)

## 5. Was die Geräte zeigen

- `UNREACH` heißt, dass ein Gerät vermisst wird. Einen Aktor mit einem D2-Profil fragt das Add-on nach jedem Befehl; antwortet er nicht, steht es nach rund sechs Sekunden da. Andere, etwa die von Eltako, lassen sich nicht fragen: Sie gelten nach zwei Befehlen hintereinander ohne Bestätigung als vermisst. Sensoren gelten als vermisst, wenn sie dreimal so lange geschwiegen haben wie üblich. Geräte, die nur senden, wenn etwas geschieht, etwa Taster, werden nicht überwacht. `STICKY_UNREACH` bleibt stehen, bis es jemand bestätigt.
- `WORKING` heißt, dass ein Befehl unterwegs ist oder das Gerät noch fährt oder dimmt.
- `ON_TIME`, zusammen mit `STATE` oder `LEVEL` geschrieben, schaltet das Gerät nach so vielen Sekunden wieder aus. Das tut das Add-on, auch nach einem Neustart dazwischen.
- `RSSI_DEVICE` ist die Stärke des letzten Telegramms: −50 dBm ist im selben Raum, −90 dBm weit weg.
- Taster haben einen Kanal je Taste, mit `PRESS_SHORT`, `PRESS_LONG` und `PRESS_LONG_RELEASE`.
- Wer ein Gerät von Hand bedient, behält das letzte Wort. Das Add-on zeigt, was das Gerät meldet.

## 6. Einstellungen

Jedes Gerät hat sie unter „Settings“, sie sind zugleich sein `MASTER`-Paramset. Einige Beispiele: ab wann ein Tastendruck lang ist, wann ein Gerät als nicht erreichbar gilt, eine Korrektur für Temperatur und Feuchte, wie lange ein Rollladen fährt, wer bei einem Heizkörperventil den Sollwert hält.

„Settings in the device“ stehen im Aktor selbst, etwa was er nach einem Stromausfall tut. Die meisten Aktoren verraten sie nicht; die Seite zeigt dann, was von hier zuletzt gespeichert wurde.

## 7. Ein Gerät oder das Gateway tauschen

**Ein Gerät ist kaputt.** Das neue anlernen oder, wenn es ein Sensor oder Taster ist, einmal senden lassen. Dann beim **alten** Gerät „Exchange“ öffnen und das neue auswählen. Es bekommt Adresse, Namen und Einstellungen.

**Das Gateway ist kaputt.** Aktoren gehorchen der Nummer des Gateways, das sie gelernt haben. Ein neues Gateway kann sie übernehmen:

1. Das alte abschalten. Es darf nicht mehr senden: Zwei Gateways mit derselben Nummer verwirren die Aktoren.
2. Das neue anschließen und unter „Gateway“ eintragen.
3. Die Seite meldet, dass Geräte einem anderen Gateway gehorchen. „Send as … from now on“ drücken.

Ein EUL32 lässt sich so oft umstellen, wie man will, ältere Gateways wie der USB 300 nur zehnmal. Sagt ein Gateway, wie oft es noch geht, zeigt es die Seite.

Geräte, die mit Smart Acknowledge angelernt sind, etwa manche Heizkörperventile, kennen das Funkmodul selbst und müssen neu angelernt werden.

## 8. Sicherung, Update, Entfernen

- Geräte, Einstellungen und die Schlüssel verschlüsselnder Geräte liegen in der Sicherung von openccu-lite. **Wer die Sicherung hat, hat die Schlüssel.** Das Programm selbst ist nicht dabei: Nach dem Wiederherstellen das Add-on noch einmal installieren.
- Ein Update wird installiert wie das erste Paket. Geräte, Einstellungen und die letzten Werte bleiben.
- Wer das Add-on entfernt, entfernt seine Geräte und Einstellungen. Die Aktoren kennen das Gateway weiter.

## 9. Wenn etwas nicht geht

| Was zu sehen ist | Woran es liegen kann |
|---|---|
| „Not connected to …“ | Ein anderes Programm benutzt den Port, oder die Adresse stimmt nicht. Steckt das Gateway an der Zentrale, den Port aus der Liste wählen. |
| „the line is open, but no EnOcean gateway answers“ | Ein EUL32 hat noch keine Firmware oder eine andere. Jedes andere Gateway muss ESP3 sprechen, mit 57600 Baud. Zeigt es sich mit zwei Ports, den anderen versuchen. |
| Ein Gerät erscheint nicht unter „Heard, not added yet“ | Zu weit weg oder keine Antenne. Im selben Raum probieren. |
| Ein Aktor gehorcht nicht | Hat er das Gateway gelernt? „Send the teach-in telegram“ noch einmal drücken, während er lernt. |
| Ein Aktor gehorcht, aber die Seite zeigt nicht, was jemand von Hand schaltet | Seine Bestätigungstelegramme sind aus. |
| Ein Gerät ist kurz nicht erreichbar, hat aber getan, was es sollte | EnOcean teilt sich die Frequenz 868,3 MHz mit HomeMatic und MAX!. Die können sie länger als eine Sekunde belegen. Nach einer Minute fragt das Add-on noch einmal. |
| Ein Rollladen hält nicht, wo er soll | Die Laufzeiten prüfen. Dann einmal ganz hinauffahren. |
| Ein Heizkörperventil tut nichts | Es hört nur zu, nachdem es sich gemeldet hat. Eine Meldung abwarten oder seine Taste drücken. |

### Der Bericht

Darin steht, wie es dem Gateway und den Geräten geht, was zuletzt befohlen, gehört und gesendet wurde, und das Ende des Protokolls. Nummern und Namen sind durch Zahlen ersetzt, nur das erste Byte einer Nummer bleibt, und Schlüssel fehlen. Ein Administrator findet ihn auf der Einstellungsseite unter „If something does not work“, solange nicht angelernt wird. Am besten gleich weitergeben, wenn etwas schiefging: Er reicht höchstens 1000 Telegramme zurück und nie weiter als bis zum letzten Start des Add-ons.

**An uns schicken:** aufschreiben, was Sie getan haben und was geschah, gern auf Deutsch, das Gerät auswählen und „Send the report to busware.de“ drücken. Wer eine Antwort möchte, schreibt dazu, wo wir ihn erreichen. Die Seite zeigt danach die Nummer des Berichts. Bitte nennen, wenn Sie irgendwo darüber schreiben, etwa in einem [Issue](https://github.com/tostmann/iface-eul32/issues).

![Unter „If something does not work“ die Felder „What is wrong“, „With which device“, „Its maker and model“ und „Whom to answer“, darunter der Knopf „Send the report to busware.de“](img/de/report.png)

Das Add-on ist von busware. Dorthin geht der Bericht über eine verschlüsselte Verbindung, mit dem, was Sie eingetragen haben, und sonst nichts. Er dient nur der Fehlersuche. Der Bericht selbst wird nach 90 Tagen gelöscht; in unseren Notizen zum Fehler können Auszüge daraus stehen. Von welcher Internetadresse er kam, wird nicht gespeichert.

**Vom Add-on schicken lassen:** „Send it by itself“ öffnen und einschalten. Derselbe Bericht geht dann hinaus, wenn ein Gerät nicht tut, was es soll, wenn sich eines nicht anlernen lässt und wenn das Add-on abgestürzt ist: ein paar Minuten danach und höchstens einmal am Tag. Das ist aus, bis Sie es einschalten, und lässt sich jederzeit wieder ausschalten.

**Selbst weitergeben:** „Save it as a file“, lesen und an ein [Issue](https://github.com/tostmann/iface-eul32/issues) hängen. Dort kann ihn jeder lesen.

### Ein Telegramm, das wir nennen

Manchmal findet sich ein Fehler am schnellsten, wenn ein Gerät ein bestimmtes Telegramm bekommt. Bitten wir darum, trägt es ein Administrator beim Gerät unter „Try a telegram“ ein. Es geht nur an dieses Gerät, außer es ist eine Taste oder ein Kontakt: Die hört jeder, der sie gelernt hat. Die Seite zeigt dann, was das Gerät binnen zehn Sekunden antwortet. Sagen Sie uns, was es getan hat. Ein Heizkörperventil oder Raumbediengerät bekommt das Telegramm, wenn es sich das nächste Mal meldet.

## 10. Grenzen

- Das Gateway darf 36 Sekunden je Stunde senden, das ist die Regel für diese Frequenz. Steckt im Gateway ein TCM 515, zeigt die Seite, wie viel davon verbraucht ist.
- Ein Gerät, das nie etwas meldet, kann einen Befehl überhören, ohne dass es jemand merkt. Ein Rollladen steht dann woanders, als das Add-on glaubt, bis er an einem Ende war. Dasselbe geschieht, wenn ihn jemand an der Wand bedient.
- Nicht jedes Gerät verhält sich so, wie sein Profil sagt. Was anders ist, bitte [melden](erproben.md).
