# PacketSlip

A lightweight Windows 11 desktop utility for simplified everyday connectivity across web, chat, and gaming apps.

## Connection Modes

- **Run locally:** On-device local routing for quick website and app access without external setup.
- **Setup online:** Prepares a cloud-assisted route for chat, voice, and games. Once setup finishes, press **Start website access** to connect. If your route stops responding, PacketSlip prompts you to run **Setup online** again.

## Controls

- **Start website access / Setup online:** Starts your active connection or prepares your online route.
- **Disconnect:** Pauses the active connection and returns to the Connect view without closing the app.
- **Connection details:** Expands or collapses quick mode, response speed, and protection status details.
- **Quit:** Stops all active processes cleanly and exits the application completely. Minimizing hides to the system tray.

## Building & Testing from Source

Requires Go `1.23+` on Windows (`amd64`):

```powershell
# Run unit tests
go test -count=1 -v ./...

# Build Windows GUI executable
go build -trimpath -ldflags="-H windowsgui -s -w" -o PacketSlip.exe .
```
