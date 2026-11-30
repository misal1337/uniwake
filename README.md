# Uniwake v1.0

Wake wired PCs on any of your UniFi sites from anywhere: from home to the office and back, with no
port forwarding and no VPN. Works on **Windows**, **macOS** and **Debian-based Linux**.

It uses the Wake-on-LAN action that **UniFi Network Application 11.1** (Release Candidate, 11.1.58)
added for wired clients. The request
goes through **UniFi Site Manager** (api.ui.com) to the site's console, and that site's gateway sends
the magic packet on the PC's own network (VLAN).

## What you need

- **UniFi Network Application 11.1 RC** (Release Candidate, 11.1.58 or newer) on every console whose
  PCs you want to wake. 11.0 and older have no Wake-on-LAN at all; Uniwake shows those consoles'
  devices with Wake turned off. While 11.1 is a Release Candidate, the console must be on UniFi's
  Release Candidate channel to get it.
- A **Site Manager API key**: sign in at [unifi.ui.com](https://unifi.ui.com) and open
  **Settings → API Keys**. The key's account must own (or be an admin of) the consoles. One key covers
  every console on that account.
- On each PC: Wake-on-LAN switched on in the BIOS/UEFI and in the network adapter's power settings,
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
UniFi uses for it. Use **…** on a row to move it up or down, copy its MAC address or
remove it.

## Privacy

- **The API key is encrypted on your computer**: DPAPI for your Windows account, the macOS Keychain, or
  the Linux desktop keyring. A Linux machine without a keyring keeps it in a file only your account can
  read. The window never sees the key, and the key goes nowhere except to UniFi.
- **No telemetry, no data collection.** No analytics, crash reports or accounts. Updates are checked only
  when you press **Check for updates** (it asks `api.github.com`). Otherwise the app only connects to
  Ubiquiti: `api.ui.com` for your consoles, devices and wake requests, and `static.ui.com` /
  `image.icon-gen.svc.ui.com` for the device pictures (cached on disk). Your device list and settings stay on your
  computer. (The window is drawn by Edge or Chrome in a separate profile. Those browsers follow their
  own settings; the app turns off sync, extensions and background mode for that profile.)
- **The source code is on public GitHub** ([misal1337/uniwake](https://github.com/misal1337/uniwake)),
  and you are free to analyze it yourself or with your own AI agent.

## Requirements and limitations

The **(i)** button in the window lists them. In short:
- **UniFi Network Application 11.1 RC** (11.1.58 or newer), with the gateway online.
- **Wired** devices only. UniFi refuses Wi-Fi clients.
- Wake-on-LAN must be on in the PC's BIOS/UEFI (and ErP/Deep Sleep off) and in its network adapter
  settings. On Windows, Fast Startup must be off to wake from shut down.
- **Macs can't be woken from shut down**, only from sleep with "Wake for network access" on, and
  Apple silicon Macs often don't respond even then. Waking Windows and Linux PCs *from* a Mac works,
  because the gateway sends the packet.

## Updates

The version at the bottom right is also a **Check for updates** button. It asks GitHub for the newest
release only when you press it. On Windows, a newer version can be installed from there: the app
downloads it, checks it against GitHub's SHA-256 checksum, replaces itself and restarts. On macOS and
Linux it opens the release page.

## Command line

The same program works from a terminal:

```
uniwake list                     the devices you added, online or not
uniwake wired                    every wired client on every console
uniwake wake PC5 -wait           wake a device by name (or any wired client by MAC)
uniwake key set -expires 2026-12-30
uniwake key                      the key's expiry date and where it is stored
uniwake serve                    run without a window (prints the local address)
```

On Windows run `"Uniwake.exe" <command>`. On macOS the program is
`"/Applications/Uniwake.app/Contents/MacOS/uniwake"`.

## Installing

| System | File | How |
|---|---|---|
| Windows 10/11 x64 | `Uniwake.exe` | Run it; nothing to install. |
| macOS 11+ (Apple silicon and Intel) | `dist/Uniwake-1.0-macOS.zip` | Unzip and move **Uniwake** to Applications. It isn't notarised yet: the first time, right-click it and choose **Open**, or run `xattr -dr com.apple.quarantine "/Applications/Uniwake.app"`. |
| Debian, Ubuntu, Linux Mint, Pop!_OS, elementary, Zorin, Kali, MX, Raspberry Pi OS (64-bit) … | `dist/uniwake_1.0_amd64.deb` or `_arm64.deb` | `sudo apt install ./uniwake_1.0_amd64.deb` |
| Any other Linux | `dist/uniwake-1.0-linux-amd64.tar.gz` / `arm64` | Unpack and run `uniwake`. |

The Linux and macOS programs are static Go binaries, so they don't depend on the distro's library
versions.

## The window

The window is the app's own page, drawn to match each system: Windows 11 (WinUI), macOS (AppKit) or
GNOME (libadwaita), in light or dark mode, with the Windows accent colour. It opens as a separate app
window in Edge, Chrome, Chromium, Brave or Vivaldi, whichever is installed, using its own profile.
Without one of those it opens in your default browser. The page is served on 127.0.0.1 only, behind
a random token, and it never sees the API key. Closing the window quits the app.

## Building

On Windows, from `Source`: `.\build.ps1`. It needs Go (pure Go, no C compiler) and go-winres. It
builds every file above, offline.

## Keeping keys out of the repository

The API key lives only in the user's profile, never in this folder. As a guard, every build runs
`uniwake key scan` over the source and the compiled programs: it decrypts the key saved on the
building PC in memory (never printing it) and fails the build if the key turns up anywhere, and it
warns about any other key-shaped text. `Source/githooks/pre-commit` runs the same check on every
commit (`git config core.hooksPath Source/githooks`, set by the build once this is a git
repository; it needs a Git with a shell, such as Git for Windows). `.gitignore` keeps builds,
packages and any settings or key files out of commits.

## Licence

MIT. See [LICENSE](LICENSE).
