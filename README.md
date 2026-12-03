# PacketSlip

A lightweight, pure Go Windows GUI frontend and safety-guarded lifecycle manager for [GoodbyeDPI](https://github.com/ValdikSS/GoodbyeDPI) (`0.2.3rc3-2`), built with zero third-party Go dependencies.

> Use only on authorized networks. PacketSlip checks HTTPS website/API reachability only and does not modify Riot Vanguard or Cloudflare WARP settings.

## Features

- **Automatic Connectivity Probing:** Tests direct HTTPS reachability (no redirects followed) across:
  - Steam Store (`store.steampowered.com`) & Steam Community (`steamcommunity.com`)
  - Discord Web (`discord.com/app`) & Discord Gateway API (`discord.com/api/v10/gateway`)
  - Riot Authentication (`auth.riotgames.com`) & Riot Status (`status.riotgames.com`)
  - Reddit (`www.reddit.com`)
  - Google (`www.google.com`, control endpoint)
- **Auto-Preset Selection (`-9` / `-5`):** Skips launching the packet engine if direct access already succeeds. Otherwise tests Recommended (`-9`) and Alternate (`-5`) presets and keeps one only when HTTPS access improves without breaking the control endpoint.
- **Pinned Engine Verification:** Fetches `goodbyedpi-0.2.3rc3-2.zip` over HTTPS (allowing redirects only to `github.com` / `.githubusercontent.com`), verifies its pinned SHA-256 (`37f96b32d050dadcc930a639eba68e1ccd57ed5c04a5f77dfca908f01905a4c5`) before extracting `goodbyedpi.exe`, `WinDivert.dll`, and `WinDivert64.sys`, and caches the verified archive in `%LOCALAPPDATA%\PacketSlip`.
- **Compatibility & Performance Guards:**
  - Refuses to start (or stops the engine) if Riot/VALORANT client processes or an active/connecting Cloudflare WARP tunnel are detected (while correctly allowing disconnected WARP).
  - Runs an optional 512 KiB Cloudflare HTTPS speed baseline and stops the engine if throughput drops below 50% across consecutive samples.
- **Clean Shutdown on Quit / Close:** Cancels all active probes/subprocesses immediately, assigns the owned `goodbyedpi.exe` process to a Windows Job Object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) with `taskkill` fallback and best-effort `WinDivert` service stop, removes the tray icon, and exits cleanly.

## Usage

Run `PacketSlip.exe` on 64-bit Windows (`amd64`):

- **Start website access / Stop website access:** Requests UAC elevation if needed, runs pre-flight checks, downloads/verifies GoodbyeDPI if not cached, and starts/stops the website engine.
- **Game / WARP (direct):** Stops any owned engine and runs read-only diagnostics (`tasklist`, `sc query vgc`, `warp-cli status`, WinDivert driver inventory, HTTPS checks, and direct speed baseline).
- **Check connection:** Tests the 8 HTTPS endpoints without changing engine state.
- **Save report:** Writes the current log output to `%LOCALAPPDATA%\PacketSlip\report.txt`.
- **Quit / Window Close (`X`):** Stops the owned engine and exits completely. Minimize hides to the system tray.
- **Tray Menu:** Right-click the tray icon to switch presets (`-9` / `-5`), flush the Windows DNS cache (`ipconfig /flushdns`), manually select an official `goodbyedpi.exe` (with SHA-256 fingerprint confirmation), or quit.

> **Note for VALORANT / Riot Vanguard:** Stop PacketSlip before launching VALORANT. If the `WinDivert` kernel driver remains loaded by Windows after stopping, reboot before launching Riot/VALORANT.

## Building & Testing from Source

Requires Go `1.23+` on Windows (`amd64`):

```powershell
# Run unit tests
go test -v ./...

# Build Windows GUI executable
go build -trimpath -ldflags="-H windowsgui -s -w" -o PacketSlip.exe .
```

## Project Structure

- `main_windows.go` — Native Win32 GUI (`user32`, `kernel32`, `shell32`, `comdlg32`, `gdi32`), tray menu, elevation, diagnostics, and shutdown lifecycle
- `access.go` — Concurrent HTTPS endpoint probes and `-9` / `-5` preset selection loop
- `classify.go` — HTTP response classification and summary formatting
- `performance.go` — 512 KiB Cloudflare HTTPS speed baseline check
- `setup.go` — Pinned GoodbyeDPI download, SHA-256 verification, zip extraction, and local file fingerprinting
- `job_windows.go` — Windows Job Object (`KILL_ON_JOB_CLOSE`), process-tree termination, and best-effort `WinDivert` driver stop
- `netbridge_test.go` — Unit tests for classification, archive verification, Win32 struct sizes, WARP status parsing, and Job Object child termination
