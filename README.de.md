# ZTE2WRT – OpenWrt-Flasher für ZTE-Router

**Installiere OpenWrt über das lokale Netzwerk, ohne das Gehäuse zu öffnen, zu löten oder einen UART-Adapter anzuschließen.**

[English version](README.md) · [Neueste Version herunterladen](https://github.com/synistr/zte-openwrt-flasher/releases/latest) · [Erste Schritte](#herunterladen-und-starten) · [Problem melden](https://github.com/synistr/zte-openwrt-flasher/issues)

Mit ZTE2WRT wollen wir möglichst viele LTE-Router von ZTE unterstützen. Die ersten beiden Geräteprofile gibt es für den **MF289F** und den **MF286D**.

Beide Router haben dieselben 20 Flash-Partitionen, die Firmware nummeriert sie aber unterschiedlich. Das Geräteprofil ordnet die Partitionen zu und legt fest, welche OpenWrt-Images zum Modell passen. Die [fünf Installationsschritte](#ablauf-im-überblick) bleiben gleich.

## Kompatibilität

Unterstützte Modelle funktionieren anbieterunabhängig, solange die 20-Partitionen-Flash-Aufteilung passt. Fehlt dein Modell, kannst du einen [Kompatibilitätsbericht schicken](#weitere-zte-modelle-unterstützen), ohne zu flashen.

| Modell | Status | Was wir wissen |
|---|---|---|
| ZTE MF289F | ✅ Unterstützt | Bestätigt auf Vodafone DE [B08](https://github.com/synistr/zte-openwrt-flasher/issues/19) und [B11](https://github.com/synistr/zte-openwrt-flasher/issues/13#issuecomment-7873890027), Vodafone IT [B01](https://github.com/synistr/zte-openwrt-flasher/issues/29), [B10](https://github.com/synistr/zte-openwrt-flasher/issues/20) und [B15](https://github.com/synistr/zte-openwrt-flasher/issues/23), T-Mobile PL [B03](https://github.com/synistr/zte-openwrt-flasher/issues/22) sowie DNA Finnland [B12](https://github.com/synistr/zte-openwrt-flasher/issues/33). Unser eigener Router ist Ver.A T2; [T1](guides/01-hardware-mtd-and-backup.md) ist noch nicht bestätigt. |
| ZTE MF286D | ✅ Unterstützt | Bestätigt auf [TIM Italien B14](https://github.com/synistr/zte-openwrt-flasher/issues/18), [Elisa B11](https://github.com/synistr/zte-openwrt-flasher/issues/21), [Three UK B08](https://github.com/synistr/zte-openwrt-flasher/issues/34), [`CR_NTTPLMF286DV1.0.1B02`](https://github.com/synistr/zte-openwrt-flasher/issues/32), [Nordic B11](https://github.com/synistr/zte-openwrt-flasher/issues/24) und [Nordic B14](https://github.com/synistr/zte-openwrt-flasher/issues/1#issuecomment-7711742005); Nordic B14 hat ein bekanntes Modemfirmware-Problem. |
| ZTE MF297D | 🧪 Nur Sicherung | Root-Zugriff bestätigt auf [Turkcell B18](https://github.com/synistr/zte-openwrt-flasher/issues/27#issuecomment-8076434921). ZTE2WRT erkennt den Router und kann ihn sichern. OpenWrt hat noch kein Image dafür, eine Installation ist deshalb nicht möglich. |
| MF297D1, MF289D, MF287 Pro, MF286C, MF282+ | 📋 [Bericht einreichen][device-report] | Noch kein Profil. Ein rein lesender Bericht hilft beim Ergänzen. |
| MF287+, MF286R, MF286A, MF286 | ⚠️ Nicht unterstützt | Der Originalfirmware fehlt der von ZTE2WRT genutzte Root-Zugriff. |

[device-report]: https://github.com/synistr/zte-openwrt-flasher/issues/new?template=compatibility_report.yml

### Weitere ZTE-Modelle unterstützen

Die Partitionstabelle für das MF286D-Profil stammt aus dem [Bericht eines Nutzers](https://github.com/synistr/zte-openwrt-flasher/issues/1). Dein Bericht zeigt uns, was wir übernehmen können und wo sich dein Modell oder deine Firmware unterscheidet.

1. Lade den [neuesten Flasher](https://github.com/synistr/zte-openwrt-flasher/releases/latest) herunter. Bis einschließlich v1.1.2 ersetzt du in den Beispielen `zte2wrt` durch `mf289f-flasher`.
2. Verbinde dich über das Original-LAN oder -WLAN mit dem Router.
3. Erzeuge den rein lesenden Bericht:

   ```bash
   ./zte2wrt-* report
   ```

   Unter Windows:

   ```powershell
   .\zte2wrt-windows-amd64.exe report
   ```

   Falls der Router nicht unter `192.168.0.1` erreichbar ist, hänge `--router 192.168.x.1` an.

   Oder starte ZTE2WRT ohne Argumente. Findet die Router-Prüfung eine unbekannte Flash-Aufteilung oder keinen Root-Zugriff, bietet der Router-Schritt **Auf GitHub melden** mit bereits ausgefülltem Formular an. Den Bericht kannst du auch unter **Details › Erweiterte Optionen › Support-Bericht** erstellen. Router ohne Root-Zugriff brauchen die Web-UI, weil der Befehl `report` denselben Zugriff wie die Installation benötigt.
4. Füge das erzeugte Markdown in das [Formular für den Kompatibilitätsbericht][device-report] ein.

> [!IMPORTANT]
> Der Befehl `report` ändert die Firmware nie und entfernt automatisch MAC-Adressen, IMEI, Zugangsdaten und rohe WLAN-Kalibrierungsdaten. Er schaltet allerdings den Factory-Modus des Routers ein. Dieser bleibt an, bis du ihn [wieder ausschaltest](#originalfirmware-behalten).

## Läuft OpenWrt bei dir schon?

> [!WARNING]
> Aktualisiere auf OpenWrt 25.12.7 oder neuer. In älteren Versionen kann [jeder mit Zugriff auf die Weboberfläche ohne Passwort Befehle als Root ausführen](https://github.com/openwrt/uhttpd/security/advisories/GHSA-788h-w5m4-j5xv). Das betrifft auch 25.12.6, das ZTE2WRT bis einschließlich v1.2.4 standardmäßig installiert hat.

Öffne in LuCI **System → Attended Sysupgrade** oder führe per SSH `owut upgrade` aus. Einstellungen und Pakete bleiben dabei erhalten.

## Herunterladen und starten

Bis einschließlich v1.1.2 beginnen die Dateinamen mit `mf289f-flasher-`. Verwende in den folgenden Befehlen den Dateinamen deines Downloads.

Lade die passende Programmdatei und `SHA256SUMS` von der [neuesten Version](https://github.com/synistr/zte-openwrt-flasher/releases/latest) herunter. Du brauchst weder das Admin-Passwort der Originalfirmware noch einen SSH-Server auf dem Router.

Wähle in der Weboberfläche oder mit der Option `--device` im Assistenten das genaue Modell vom Typenschild deines Routers. Die Profilwahl ist unabhängig von Mobilfunkanbieter und SIM-Karte.

### Windows

Starte `zte2wrt-windows-amd64.exe` per Doppelklick oder öffne den Terminal-Wizard in PowerShell:

```powershell
.\zte2wrt-windows-amd64.exe wizard
```

### Linux und macOS

```bash
chmod +x zte2wrt-*
./zte2wrt-*          # Geführte Browser-Oberfläche
./zte2wrt-* wizard   # Geführter Terminal-Ablauf
```

<p align="center">
  <img src="assets/webui-de.png" alt="ZTE2WRT Web-UI" width="760">
</p>

### Was der Flasher übernimmt

- Erkennung der Originalfirmware und Aktivierung des Factory-Modus
- Temporären Root-Zugriff über den vorhandenen `chkSvr`-Dienst
- Sicherung und Prüfung aller 20 Flash-Partitionen
- Offline-Prüfungen für FIT, SquashFS und U-Boot
- Temporäre OpenWrt-Installation mit Sicherung des Originalkernels im RAM
- Dauerhafte OpenWrt-Installation
- Optionale Vier-Kern-IRQ- und RPS-Optimierung beim MF289F

## Vor dem Flashen

> [!CAUTION]
> Lass den Router während der Installation eingeschaltet. Falls er nicht mehr startet, kann die Wiederherstellung das Öffnen des Gehäuses und einen 3,3-V-UART-Adapter erfordern.

ZTE2WRT prüft die exakte 20-Partitionen-Flash-Aufteilung, UBI-Zuordnung und das Stock-Kernel-Format gegen die Profile für MF289F und MF286D unabhängig vom Mobilfunkanbieter und stoppt vor jedem Schreibzugriff, falls das Layout abweicht.

- In Schritt 1 wird Internetzugang benötigt, um die OpenWrt-Images herunterzuladen und vorzubereiten.
- Verwende nach Stage 1 Ethernet, sofern du für den MF289F kein [Image mit Setup-WLAN](scripts/prepare_initramfs_wifi_files.sh) vorbereitet hast.
- Der Flasher sichert und prüft alle 20 Partitionen vor dem ersten Schreibzugriff.
- Verwende für jeden einzelnen Router einen eigenen Sicherungsordner. Lassen sich vorhandene Dateien nicht anhand des Manifests prüfen, bewahre sie auf und wähle einen neuen Ordner. Die Modellbezeichnung allein identifiziert kein einzelnes Gerät.
- Vor dem Schreiben prüft der Flasher, ob Partitionstabelle, UBI-Zuordnung, Sicherung und Images zum gewählten Profil passen. Die Partitionstabelle allein belegt keine Kompatibilität des Bootloaders.
- Scheitert die Größenänderung des Kernel-Volumes oder lässt sich der Schreibvorgang nicht bestätigen, versucht der Flasher in Stage 1 einen Rollback aus dem RAM und meldet das Ergebnis.

## Ablauf im Überblick

```text
1. Images vorbereiten
   Offizielles initramfs herunterladen und prüfen
   Standard- oder angepasstes sysupgrade-Image vorbereiten und prüfen

2. Prüfen und sichern
   Factory-Modus aktivieren
   Firmware und Partitionslayout erkennen
   Alle 20 Flash-Partitionen sichern und prüfen

3. Temporäres OpenWrt starten
   Originalkernel im RAM sichern
   Temporäres Image schreiben und durch Zurücklesen prüfen
   Bis zu drei Schreibversuche

4. Dauerhaftes OpenWrt installieren
   Mit 192.168.1.1 verbinden
   WLAN und Modem prüfen
   Das vorbereitete sysupgrade-Image installieren

5. Einrichtung abschließen
   Root-Passwort setzen
   QMI-LTE konfigurieren
   Beim MF289F optional die Vier-Kern-Leistungsoptimierung aktivieren
   OpenWrt-Konfigurationsbackup speichern
```

Die [Flasher-Dokumentation](flasher/README.md) beschreibt beide Profile. Die [manuelle Installationsanleitung](guides/02-openwrt-installation.md) verwendet die Images und Partitionsnummern des MF289F.

## So funktioniert der Root-Zugriff auf der Originalfirmware

Der Flasher verwendet Funktionen, die bereits in der ZTE-Originalfirmware vorhanden sind.

1. Er aktiviert den Factory-Modus über die vorhandene `CHANGE_MODE`-Web-API.
2. Er liest die Firmware-Version über `chkSvr` auf TCP-Port 3535.
3. Er verwendet den vorhandenen `0xd1`-Befehlshandler, um ein temporäres Skript als Root zu laden und auszuführen.
4. Ein kurzlebiger HTTP-Listener gibt die Ausgabe zurück und wird anschließend geschlossen. Fehlt der Originalfirmware `curl`, laufen Skript und Ausgabe stattdessen über TFTP.
5. Auf der Originalfirmware wird nichts dauerhaft installiert.

### Originalfirmware behalten

Der Factory-Modus bleibt auch nach einem Neustart an und gibt jedem in deinem Netzwerk über Port 3535 Root-Zugriff. Wenn du OpenWrt doch nicht installierst, schalte ihn wieder aus:

```bash
./zte2wrt-* factory-off
```

Falls der Router nicht unter `192.168.0.1` erreichbar ist, hänge `--router 192.168.x.1` an. In der Web-UI findest du den Knopf unter **Details › Erweiterte Optionen › Original-Firmware behalten**.

Firmware-Decompilierung und erfolgreiche Installationen bestätigen diesen Weg auf regionalen MF289F-Builds wie Vodafone DE B08 und B11, Vodafone IT und T-Mobile PL sowie MF286D-Builds wie TIM Italien, Elisa und Nordic.

Technische Details stehen in der [Installationsanleitung](guides/02-openwrt-installation.md).

<details>
<summary><strong>Hinweise zum ersten Start</strong></summary>

### Windows

Prüfe `SHA256SUMS` und wähle bei einer SmartScreen-Meldung **Weitere Informationen → Trotzdem ausführen**.

Erlaube den Flasher in der Windows-Firewall im **Privaten Netzwerk**. Der Router muss den temporären Rückkanal auf dem Computer erreichen können.

### macOS

Prüfe `SHA256SUMS` und entferne anschließend das Quarantäne-Attribut der heruntergeladenen Datei:

```bash
xattr -d com.apple.quarantine ./zte2wrt-*
```

### Linux

Erlaube bei aktiver Firewall vorübergehend Rückverbindungen vom Router:

```bash
sudo ufw allow from 192.168.0.1
```

Entferne die Regel nach der Installation:

```bash
sudo ufw delete allow from 192.168.0.1
```

</details>

<details>
<summary><strong>Selbst bauen</strong></summary>

Go 1.26 oder neuer wird benötigt.

```bash
cd flasher
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" \
  -o zte2wrt ./cmd/zte2wrt
```

Alle Befehle und Entwicklungsdetails stehen in der [Flasher-Dokumentation](flasher/README.md).

</details>

## Wiederherstellung

- Stage 1 bestätigt den Rollback mit Exit-Code 31 und der vollständigen Meldung `ROLLBACK_VERIFIED_OK`.
- Bleibt der Rollback unbestätigt (32), schlägt die Prüfung der Stock-Volumes fehl (33) oder scheitert die abschließende Synchronisierung (34), lass den Router eingeschaltet und folge vor einem Neustart den Hinweisen auf dem Bildschirm.
- Eine automatische Rückkehr von OpenWrt zur Originalfirmware ist derzeit nicht verfügbar.
- Bewahre das gesamte Backup privat auf. Es enthält gerätespezifische Kalibrierungsdaten, MAC-Adressen und Zugangsdaten.
- ART, MAC und Konfiguration liegen beim MF289F auf mtd9, mtd10 und mtd12, beim MF286D auf mtd1, mtd2 und mtd4.

Für die serielle Wiederherstellung gibt es die OpenWrt-Anleitungen für UART und TFTP zum [MF289F](https://openwrt.org/toh/zte/mf289f) und [MF286D](https://openwrt.org/toh/zte/mf286d).

## Dokumentation

- [Hardware, Partitionen und Backup](guides/01-hardware-mtd-and-backup.md)
- [Manuelle OpenWrt-Installation für den MF289F](guides/02-openwrt-installation.md)
- [WLAN, LTE und Einrichtung nach der Installation](guides/03-wifi-lte-and-post-install.md)
- [Flasher-Befehle und Entwicklung](flasher/README.md)

Bereitgestellt für Bildungszwecke und für Besitzer, die ihre eigene ZTE-Hardware warten oder migrieren.
