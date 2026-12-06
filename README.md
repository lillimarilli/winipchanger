<div align="center">
  <img src="docs/logo.png" alt="WinIPChanger Logo" width="96" height="96" />
  <h1>WinIPChanger</h1>
  <p><strong>Schneller Netzwerk-Profilwechsel direkt neben der Windows-Uhr (System-Tray)</strong></p>
  <p>Statische IP &bull; Zweit-IP (+Alias) &bull; 1-Klick DHCP &bull; Live Gateway-Ping &bull; UAC-freier Autostart &bull; Windows 11 Flat Dark UI</p>
  <p>
    <strong>🇩🇪 Deutsch</strong> &nbsp;|&nbsp; <a href="README.en.md">🇬🇧 English Documentation</a>
  </p>
</div>

---

## Überblick

**WinIPChanger** ist ein schlankes, portables Windows-Werkzeug (nur **eine einzelne `.exe`**, keine Installation oder Laufzeitumgebung nötig), mit dem sich IPv4-Netzwerkprofile für beliebige Ethernet-, USB-LAN- und WLAN-Adapter in Sekundenschnelle über das System-Tray umschalten lassen:

- **Links-Klick auf das Tray-Icon:** Öffnet sofort das **Schnellwechsel-Flyout** mit Live-Adapterstatus, gespeicherten Profilen und 1-Klick-Rückkehr auf DHCP.
- **Rechts-Klick auf das Tray-Icon:** Öffnet das kompakte **Admin-Menü** zum Anlegen, Bearbeiten oder Löschen von Netzwerk-Profilen.
- **Fix neben der Uhr:** Pinnt das Tray-Icon unter Windows 11 automatisch direkt neben die Uhrzeit (kein doppeltes Klicken über das `^`-Überlaufmenü nötig).

---

## Download (Fertige `.exe`)

| Betriebssystem | Architektur | Edition | Direkt-Download |
| :--- | :--- | :--- | :--- |
| **Windows 10 / 11** | `x86_64` (`amd64`) | **Portable Einzeldatei (`WinIPChanger.exe`)** | [**WinIPChanger.exe (Latest Release)**](https://github.com/lillimarilli/winipchanger/releases/latest/download/WinIPChanger.exe) |

---

## Screenshots

### System-Tray Flyout-Menüs (Links-Klick = Schnellwechsel &nbsp;|&nbsp; Rechts-Klick = Admin-Menü)

<table>
  <tr>
    <th width="54%">Links-Klick: Schnellwechsel &amp; Live-Status</th>
    <th width="46%">Rechts-Klick: Kompaktes Admin-Menü</th>
  </tr>
  <tr>
    <td align="center">
      <img src="docs/screenshots/01-quick-switch.png" alt="WinIPChanger Schnellwechsel-Menü" />
    </td>
    <td align="center">
      <img src="docs/screenshots/02-admin-menu.png" alt="WinIPChanger Rechtsklick Admin-Menü" />
    </td>
  </tr>
</table>

### Profil-Verwaltung & Editor (Vorausgefülltes Subnetz, Zweit-IPs & DNS-Schnellwahl)

![Profil-Editor](docs/screenshots/03-profile-editor.png)

### Programm-Einstellungen (Taskleisten-Design, Tray-Fixierung & UAC-freier Autostart)

![Programm-Einstellungen](docs/screenshots/04-settings.png)

---

## Hauptfunktionen

- **3 Profil-Modi pro Netzwerkkarte:**
  - **Statische IP:** Setzt IP-Adresse, Subnetzmaske, Standard-Gateway sowie primären/sekundären DNS-Server.
  - **Zweit-IP (`+Alias`):** Fügt eine zusätzliche IP-Adresse auf die Karte hinzu, **ohne** die bestehende Haupt-IP bzw. Internetverbindung zu trennen (ideal zur Einrichtung von Kameras, Routern, SPS-Steuerungen oder Kassensystemen in fremden Subnetzen).
  - **Automatisch (`DHCP`):** Stellt IP- und DNS-Bezug mit einem Klick wieder auf DHCP zurück.
- **Mehrere IPs pro Profil:** Beliebig viele zusätzliche IP-/Subnetz-Paare direkt innerhalb eines Profils speicherbar.
- **Komfort-Eingabe im Editor:**
  - Standard-Subnetzmaske **`255.255.255.0`** ist beim Anlegen sofort vorausgefüllt.
  - Unterstützt Kurzschreibweise wie `/24`, `/23`, `/16` sowie Schnellwahl-Chips für Subnetzmasken und DNS-Server (*Wie Gateway*, *Cloudflare `1.1.1.1`*, *Google `8.8.8.8`*, *Quad9 `9.9.9.9`*).
  - **„Aktuelle Werte übernehmen“:** Liest per Klick die momentane Konfiguration einer Karte (auch bei ausgestecktem Netzwerkkabel z. B. an USB-Ethernet-Adaptern!) direkt ins Formular ein.
- **Live-Prüfung & Schnellwerkzeuge:**
  - Automatische Erkennung des gerade aktiven Profils (`✓ Aktiv`) anhand der tatsächlichen Windows-Netzwerkkonfiguration.
  - Optionaler **DNS-Cache-Flush** (`DnsFlushResolverCache`) und **ICMP-Gateway-Ping** (Latenzanzeige in `ms`) direkt nach jedem Umschalten.
  - Klick auf eine aktive Karte kopiert deren IPv4-Adresse direkt in die Zwischenablage.
- **Keine nervigen UAC-Abfragen im Alltag:**
  - Läuft im Normalstart ohne Admin-Popup im Tray und fordert Rechte nur bei Bedarf an.
  - Über die Option **„Mit Windows starten (ohne UAC-Abfrage)“** trägt sich WinIPChanger sauber in die Windows-Aufgabenplanung ein und schaltet Profile fortan komplett ohne Bestätigungsfenster um.
- **Modernes Windows-11-Flat-Design:**
  - Doppelt gepuffertes GDI-Flyout mit echten abgerundeten DWM-Ecken (`DWMWCP_ROUND`), wahlweise gekoppelt an die **Windows-Taskleisten- & Akzentfarbe** oder im festen **Flat Dunkelgrau (`#202020`)**.
  - Unsichtbares Hintergrund-Vorladen (`Warmup`) des Verwaltungsfensters ohne weißes Aufblitzen beim Öffnen.
- **JSON Import & Export:** Alle Profile liegen lesbar unter `%APPDATA%\WinIPChanger\config.json` und lassen sich per Dialog auf weitere PCs/Laptops übertragen.

---

## Selbst kompilieren (Build from Source)

Voraussetzung: **Go 1.22+** unter Windows (`CGO_ENABLED=0` kompatibel, keine C-Compiler nötig).

```powershell
# Komplett-Build inkl. App-Icon & Windows-Manifest (.syso)
.\build.ps1
```

Oder manuell Schritt für Schritt:

```powershell
go run . --gen-icon app.ico
go run github.com/akavel/rsrc@latest -ico app.ico -manifest app.manifest -o rsrc_windows_amd64.syso
go build -ldflags="-H=windowsgui -s -w" -o WinIPChanger.exe .
```

---

## Projektstruktur

```text
winipchanger/
├── main.go                       # Einstiegspunkt, Single-Instance-Mutex, CLI-Helfer
├── app.manifest                  # PerMonitorV2 High-DPI Windows-Manifest
├── build.ps1                     # PowerShell Build-Skript
└── internal/
    ├── adminui/                  # Vorgeladenes Flat-Dark Verwaltungsfenster (WebView2)
    ├── autostart/                # UAC-freier Windows-Autostart via Aufgabenplanung
    ├── config/                   # JSON-Profilverwaltung, Validierung & CIDR-Konvertierung
    ├── network/                  # Win32 IP-Helper, Registry-Auslesung, Netsh, ICMP-Ping & DNS-Flush
    ├── theme/                    # Auslesen der Windows-Taskleisten- & DWM-Akzentfarben
    ├── tray/                     # System-Tray-Host, Auto-Pinning neben Uhr & GDI-Flyouts
    └── winutil/                  # Zwischenablage & native Datei-Dialoge (comdlg32)
```

---

## Lizenz

Veröffentlicht unter der [MIT-Lizenz](LICENSE).
