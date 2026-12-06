<div align="center">
  <img src="docs/logo.png" alt="WinIPChanger Logo" width="96" height="96" />
  <h1>WinIPChanger</h1>
  <p><strong>Fast IPv4 Network Profile Switcher in the Windows System Tray</strong></p>
  <p>Static IP &bull; Secondary Alias IP (+IP) &bull; 1-Click DHCP &bull; Live Gateway Ping &bull; UAC-Free Autostart &bull; Windows 11 Flat Dark UI</p>
  <p>
    <a href="README.md">🇩🇪 Deutsche Dokumentation</a> &nbsp;|&nbsp; <strong>🇬🇧 English</strong>
  </p>
</div>

---

## Overview

**WinIPChanger** is a lightweight, single-executable Windows tray utility (~3.7 MB, zero external dependencies) for switching network IPv4 configurations on Ethernet, USB-Ethernet, and Wi-Fi adapters with a single click:

- **Left-Click on Tray Icon:** Opens a native, instant **Quick-Switch Flyout** displaying live adapter status, saved profiles, and 1-click fallback to DHCP.
- **Right-Click on Tray Icon:** Opens a compact **Admin Menu** to create, snapshot, edit, or delete network profiles.
- **Pinned Next to Clock:** Automatically promotes its Windows 11 tray icon next to the system clock so you never need an extra click on the `^` overflow menu.

---

## Screenshots

<table>
  <tr>
    <th width="54%">Left-Click: Quick Profile Switcher</th>
    <th width="46%">Right-Click: Compact Admin Menu</th>
  </tr>
  <tr>
    <td align="center">
      <img src="docs/screenshots/01-quick-switch.png" alt="Quick Switch Flyout" />
    </td>
    <td align="center">
      <img src="docs/screenshots/02-admin-menu.png" alt="Compact Admin Menu" />
    </td>
  </tr>
</table>

### Profile Manager & Editor

![Profile Editor](docs/screenshots/03-profile-editor.png)

### Application Settings

![Settings](docs/screenshots/04-settings.png)

---

## Key Features

- **Static IP, Alias IP (`+IP`), and DHCP Modes:** Switch an adapter completely or add a secondary IP alongside an active DHCP/office connection without losing internet access.
- **Pre-Filled Subnet Mask & CIDR Support:** `255.255.255.0` is pre-filled automatically; accepts `/24`, `/23`, `/16` shorthand and includes 1-click DNS presets.
- **Unplugged USB NIC Support:** Reads static IP/Subnet/Gateway configuration even when the Ethernet cable is disconnected.
- **UAC-Free Logon Autostart:** Optional Windows Task Scheduler integration runs elevated in the system tray at login so profile switches happen silently without UAC prompts.
- **JSON Import & Export:** Easily back up or share network profiles across machines.

---

## Building from Source

Requires **Go 1.22+** on Windows:

```powershell
.\build.ps1
```

---

## License

Released under the [MIT License](LICENSE).
