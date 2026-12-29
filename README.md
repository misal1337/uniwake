# Uniwake v2.4

Wake wired PCs on any of your UniFi sites from anywhere: from home to the office and back, with no
port forwarding and no VPN. Works on **Windows**, **macOS**, **Debian-based Linux** and **Android**
(phones, tablets and Android TV).

It uses the Wake-on-LAN action that **UniFi Network Application 11.1** (Release Candidate, 11.1.58)
added for wired clients. The request
goes through **UniFi Site Manager** (api.ui.com) to the site's console, and that site's gateway sends
the magic packet on the PC's own network (VLAN).

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/screenshot-dark.png">
    <img src="docs/screenshot-light.png" width="480" alt="Uniwake on Windows: PCs on two UniFi sites, Home and Office, each with its online state and a Wake button">
  </picture>
</p>

## What you need

- **UniFi Network Application 11.1** or newer on every console whose
  PCs you want to wake. 11.0 and older have no Wake-on-LAN at all; Uniwake shows those consoles'
  devices with Wake turned off. While 11.1 is a Release Candidate, the console must be on UniFi's
  Release Candidate channel to get it.
- A **Site Manager API key**: sign in at [unifi.ui.com](https://unifi.ui.com) and open
  **Settings → API Keys**. The key's account must own (or be an admin of) the consoles. One key covers
  every console on that account.
- On each PC: Wake-on-LAN switched on in the BIOS/UEFI and in the network adapter's power settings,
  **Fast Startup turned off** on Windows (see [Requirements and limitations](#requirements-and-limitations)),
  a **wired** connection, and power at the wall.

## Using it

1. Start the app. The first time, paste your API key and set its **expiry date**. UniFi doesn't
   report when a key expires, so the app reminds you from the date you enter. The key is checked
   with UniFi, then stored:
   - Windows: encrypted for your Windows account (DPAPI)
   - macOS: your login Keychain
   - Linux: your desktop keyring (Secret Service, via `secret-tool`); on a machine without one, a
     file only you can read
2. Click **Add devices**. The app lists every wired client your consoles report through Site Manager.
   Tick the PCs you want; only those appear in the main window.
3. Click **Wake**. The row shows "waiting for it to come online…" until UniFi sees the PC.

The line under the title shows how many days the key has left. Five days before the date, and
whenever UniFi refuses the key, a banner asks for a new one. To add a new key at any time (replacing
the current one), change its date or forget it, click the **key** button at the top (or the expiry
line). The **(i)** button shows the requirements and limitations. Each device shows the picture
UniFi uses for it. Use **…** on a row to move it up or down in its group, move the
whole group (console) up or down, copy its MAC address or
remove it.

## Remote Desktop (Windows and Android)

Each device in the Windows app has a **Remote Desktop** button (the screen with an arrow). Enter the
PC's address (a **Tailscale IP**, a **static IP** or a **DDNS name**), the **port** (3389 unless you
changed it), the **user name** and the **password**, then **Save**. After that the button connects
straight away: it opens Windows' own **Remote Desktop Connection** (`mstsc.exe`) and signs in for
you. To change or remove the details, use **Edit Remote Desktop details…** in the row's **…** menu.

- **Up to five ways to connect per PC**, say its DDNS name, its LAN address and its Tailscale address:
  choose **+ Add another way to connect** in the details. Each has its own address, port and login and
  a name you can change (until you do, Uniwake calls it DDNS, LAN, Tailscale or Public IP after its
  address). With more than one, the button asks which to use; with one, it connects straight away.

- The password is saved encrypted for your Windows account (DPAPI) and is never shown again. On
  Connect it is handed to Windows Credential Manager (as `TERMSRV/<address>`, the entry Remote
  Desktop Connection reads); it never appears on a command line or in a file. **Forget** removes it
  from both.
- **Remote Desktop backup** (bottom left) saves the details of all your PCs, passwords included,
  into one file encrypted with a password you choose (AES-256), and restores them on another PC or
  Windows account. Restoring matches the PCs by name.
- The PC needs Remote Desktop switched on (Windows Pro or higher) and a route from where you are:
  Tailscale on both PCs is the simplest way through CG-NAT; a static IP or DDNS name needs the port
  forwarded on the router.
- **An account without a password:** tick **This account has no password** instead of entering one.
  Uniwake then signs in with the user name and an empty password.
- **Several PCs behind one address** (one DDNS name, a port per PC): Windows remembers only one
  login per address, ignoring the port, so its own *Remember me* keeps just the last PC. Uniwake keeps
  one login per PC and hands Windows the right one, with the right user name, before each connection,
  so switching between them signs straight in. A PC like that needs its password (or *no password*)
  saved in Uniwake: connecting asks for it the first time.
- Wake the PC first and wait until it shows Online.

### On Android

Phones and tablets have the same button, with **Remote Desktop built in**: the PC's desktop opens in
Uniwake itself, no other app needed. It is [FreeRDP](https://github.com/FreeRDP/FreeRDP), the open
source Remote Desktop client.

- **Resolution and scaling** per way to connect: by default every pixel of the screen, drawn larger to
  match. Both can also be changed during a session.
- Pointer (touchpad) or direct touch, the on-screen keyboard, a hardware keyboard and mouse, a shared
  clipboard for text, and an **admin session** (as `mstsc /admin`).
- The login is saved encrypted with the Android Keystore, or typed in when you connect and remembered
  if you want. The PC's certificate is checked against Android's own list, and you are asked about one
  it doesn't know.
- It needs a 64-bit (arm64) phone or tablet. There is no Remote Desktop on Android TV, and Remote
  Desktop backup is only in the Windows app.

## Privacy

- **The API key is encrypted on your device**: DPAPI for your Windows account, the macOS Keychain, the
  Linux desktop keyring, or the Android Keystore. A Linux machine without a keyring keeps it in a file
  only your account can read. The window never sees the key, and the key goes nowhere except to UniFi.
- **No telemetry, no data collection.** No analytics, crash reports or accounts. Updates are checked only
  when you press **Check for updates** (it asks `api.github.com`). Otherwise the app only connects to
  Ubiquiti: `api.ui.com` for your consoles, devices and wake requests, and `static.ui.com` /
  `image.icon-gen.svc.ui.com` for the device pictures (cached on disk). Your device list and settings stay on your
  computer. (On macOS and Linux the window is drawn by Edge or Chrome in a separate profile. Those browsers follow their
  own settings; the app turns off sync, extensions and background mode for that profile.)
- **The source code is on public GitHub** ([misal1337/uniwake](https://github.com/misal1337/uniwake)),
  and you are free to analyze it yourself or with your own AI agent.

## Requirements and limitations

The **(i)** button in the window lists them. In short:
- **UniFi Network Application 11.1 RC** (11.1.58 or newer), with the gateway online.
- **Wired** devices only. UniFi refuses Wi-Fi clients.
- Wake-on-LAN must be on in the PC's BIOS/UEFI (and ErP/Deep Sleep off) and in its network adapter
  settings.
- **On Windows, turn off Fast Startup**, or the PC won't wake from shut down: open the old
  **Control Panel → Power Options → Choose what the power buttons do**, click **Change settings that
  are currently unavailable**, untick **Turn on fast startup (recommended)** and click **Save changes**.
- **Macs can't be woken from shut down**, only from sleep with "Wake for network access" on, and
  Apple silicon Macs often don't respond even then. Waking Windows and Linux PCs *from* a Mac works,
  because the gateway sends the packet.

## Updates

The version at the bottom right is also a **Check for updates** button. It asks GitHub for the newest
release only when you press it. On Windows, a newer version can be installed from there: the app
downloads it, checks it against GitHub's SHA-256 checksum, replaces itself and restarts. On
Android it downloads and checks the new APK the same way and Android installs it: the first time,
Android asks you to allow Uniwake to install apps (only for its own updates). On macOS and Linux
it opens the release page.

## Command line

The same program works from a terminal:

```
uniwake list                     the devices you added, online or not
uniwake wired                    every wired client on every console
uniwake wake "Study PC" -wait    wake a device by name (or any wired client by MAC)
uniwake key set -expires 2026-12-30
uniwake key                      the key's expiry date and where it is stored
uniwake serve                    run without a window (prints the local address)
```

On Windows run `"Uniwake.exe" <command>`. On macOS the program is
`"/Applications/Uniwake.app/Contents/MacOS/uniwake"`.

## Installing

Download from the [Releases page](https://github.com/misal1337/uniwake/releases/latest):

| System | File | How |
|---|---|---|
| Windows 10/11 x64 | `Uniwake.exe` | Run it; nothing to install. Code-signed from v2.0. |
| macOS 11+ (Apple silicon and Intel) | `Uniwake-2.4-macOS.zip` | Unzip and move **Uniwake** to Applications. It isn't notarised yet: the first time, right-click it and choose **Open**, or run `xattr -dr com.apple.quarantine "/Applications/Uniwake.app"`. |
| Debian, Ubuntu, Linux Mint, Pop!_OS, elementary, Zorin, Kali, MX, Raspberry Pi OS (64-bit) … | `uniwake_2.4_amd64.deb` or `_arm64.deb` | `sudo apt install ./uniwake_2.4_amd64.deb` |
| Any other Linux | `uniwake-2.4-linux-amd64.tar.gz` / `arm64` | Unpack and run `uniwake`. |
| Android 12+ phones, tablets and Android TV (ARM 32/64-bit) | `Uniwake-2.4-android.apk` | Open the file on the device and allow installing from that app when Android asks. On a TV, copy it over with a file manager app or `adb install`. |

The Linux, macOS and Android programs are static Go binaries, so they don't depend on the system's
library versions.

## The window

On **Windows** the window is native: drawn by the app itself with Direct2D and DirectWrite in the
Windows 11 style, over an **Acrylic** (default), **Mica** or **Solid** background, in light or dark
mode with your accent colour. Text is drawn the way Windows 11's own apps draw it, so it is equally
sharp on all three backgrounds. Snap layouts show on the Maximise button.

On **macOS and Linux** the window is the app's own page, drawn to match the system: macOS (AppKit)
or GNOME (libadwaita), in light or dark mode. It opens as a separate app window in Edge, Chrome,
Chromium, Brave or Vivaldi, whichever is installed, using its own profile. Without one of those it
opens in your default browser. The page is served on 127.0.0.1 only, behind a random token, and it
never sees the API key. Closing the window quits the app.

On Android the same page fills the screen in Material 3 style, with your Material You colour, and
works with a TV remote's arrow keys. On a TV, press OK on a text field to type in it. The back
button closes dialogs, then the app.

## Building

On Windows, from `Source`: `.\build.ps1`. It needs Go (pure Go, no C compiler) and go-winres. For
the Android app it also needs the Android SDK (build-tools 36.1.0 and platform 36), a JDK 21 and the
Remote Desktop library, made once with `Source/android/freerdp/build-native.sh arm64-v8a` (Android NDK
r29). It builds every file above.

## Licence

MIT. See [LICENSE](LICENSE). The software Uniwake includes (Go; on Android also FreeRDP and OpenSSL) and
its licences: [licences.txt](Source/web/licences.txt), also in the app under (i).
