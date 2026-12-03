# PacketSlip

A pure Go, dark-mode Windows 11 GUI utility (zero third-party Go dependencies) that bundles **GoodbyeDPI**, **zapret (`winws.exe`)**, and **ByeDPI (`ciadpi.exe`)** directly inside a single offline executable to bypass TLS/SNI deep packet inspection on restricted networks.

> Use only on authorized networks. PacketSlip checks HTTPS website/API reachability and does not modify Riot Vanguard or Cloudflare WARP settings.

## Modes

- **Full Bypass (Discord + UDP):** Runs system-wide WinDivert strategies (**GoodbyeDPI** `-5`, `-9`, reverse-frag, TTL, and **zapret** `winws.exe` TCP split/disorder/fake + UDP/QUIC `443` & `50000–50100`). Requests UAC elevation and enforces Riot Vanguard / active Cloudflare WARP compatibility guards (while correctly allowing disconnected WARP).
- **Vanguard-Safe (No Driver):** Runs **ByeDPI** (`ciadpi.exe` on `127.0.0.1:10808`) completely in userspace with **zero kernel drivers** (`WinDivert64.sys` is never loaded) and **no UAC prompt**. Automatically snapshots, enables, and restores Windows system proxy settings (`HKCU\...\Internet Settings`).

## Features

- **Offline Bundled Engines (`//go:embed`):** Bundles GoodbyeDPI (`0.2.3rc3-2`), zapret (`winws.exe`), and ByeDPI (`v0.17.3`) inside `PacketSlip.exe` for offline first-run operation—no runtime downloads required.
- **Smart Strategy Discovery & Persistence:**
  - Probes 8 HTTPS endpoints: Steam Store, Steam Community, Discord Web, Discord Gateway API, Riot Authentication, Riot Status, Reddit, and Google (control).
  - Ranks working strategies (prioritizing Discord and Riot alongside Steam and Reddit) without breaking the Google control endpoint.
  - Saves the winning strategy per mode to `%LOCALAPPDATA%\PacketSlip\config.json` and reconnects with it immediately on future launches; click **Re-scan** anytime to re-evaluate all strategies.
- **Modern Dark-Mode Windows 11 UI:** HiDPI-aware native Win32 UI with DWM dark titlebar, rounded owner-drawn controls, live colored status indicator dot, dark-themed `Consolas` log card, and tray support.
- **Clean Shutdown on Quit / Close:** Cancels all active probes immediately, terminates spawned engine process trees via Windows Job Objects (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) with `taskkill` fallback, restores Windows proxy settings, stops `WinDivert` best-effort, and exits with zero leftover background processes.

## Limitations

- **DPI vs. IP/Routing Blocks:** Local DPI bypass tools work when TCP handshakes succeed and an ISP/firewall drops or resets the connection during TLS SNI inspection. They **cannot** bypass upstream IP/routing-layer blocks (where raw TCP `SYN` times out) or blocked UDP game/VPN ports.
- **Riot Vanguard Note:** In **Full Bypass** mode, stop PacketSlip before launching VALORANT. If Windows keeps `WinDivert64.sys` loaded after stopping, use **Vanguard-Safe (No Driver)** mode or reboot before gaming.

## Usage

Run `PacketSlip.exe` on 64-bit Windows (`amd64`):

- Select **Full Bypass (Discord + UDP)** or **Vanguard-Safe (No Driver)**.
- **Start website access / Stop website access:** Starts or stops the active bypass engine.
- **Game / WARP (direct):** Stops any owned engine, restores proxy settings, and runs read-only diagnostics (`tasklist`, `sc query vgc`, `warp-cli status`, WinDivert driver inventory, HTTPS checks, and direct speed baseline).
- **Check:** Re-tests the 8 HTTPS endpoints.
- **Re-scan:** Clears/bypasses the saved strategy and scans every bundled strategy for the selected mode.
- **Save:** Writes the log to `%LOCALAPPDATA%\PacketSlip\report.txt`.
- **Quit / Window Close (`X`):** Stops the active engine, restores proxy settings, and exits completely. Minimize hides to the system tray when available.

## Building & Testing from Source

Requires Go `1.23+` on Windows (`amd64`):

```powershell
# Run unit tests
go test -v ./...

# Build standalone Windows GUI executable (with embedded engines)
go build -trimpath -ldflags="-H windowsgui -s -w" -o PacketSlip.exe .
```

## Project Structure

- `main_windows.go` — HiDPI Win32 dark-mode GUI, owner-drawn buttons, DWM styling, tray menu, elevation, diagnostics, and shutdown lifecycle
- `access.go` — Concurrent HTTPS probes (direct and via local proxy), strategy scoring, and auto-connect / re-scan loop
- `strategies.go` — Strategy definitions for GoodbyeDPI, zapret (`winws.exe`), and ByeDPI (`ciadpi.exe`), plus endpoint scoring
- `embed_assets.go` & `assets/` — Embedded engine binaries extracted on demand
- `config.go` — Persistent per-mode strategy memory (`%LOCALAPPDATA%\PacketSlip\config.json`)
- `proxy_windows.go` — Windows registry + WinINet system proxy snapshot, enable, and restore
- `job_windows.go` — Windows Job Object (`KILL_ON_JOB_CLOSE`), process-tree termination, and best-effort `WinDivert` driver stop
- `classify.go` & `performance.go` — HTTP response classification and 512 KiB Cloudflare HTTPS speed baseline check
- `netbridge_test.go` — Unit tests for classification, struct sizes, WARP status parsing, embedded asset extraction, strategy scoring, config round-trip, and Job Object termination
