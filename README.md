# PocketLauncher

Launch applications on your Windows PC from your phone, from anywhere.

PocketLauncher pairs your phone with your PC and gives you a set of buttons. Each button runs one action
that you configure on the PC: open a website in a new browser tab, close the current browser tab, or start
a program such as Discord, Steam or Riot Client.

## Download

| Device     | Link |
|------------|------|
| Windows PC | [PocketLauncher.exe](https://github.com/Q9Kawaii/pocket-launcher/releases/latest/download/PocketLauncher.exe) |
| Phone      | [q9kawaii.github.io/pocket-launcher](https://q9kawaii.github.io/pocket-launcher/) |

## Setup

1. Run `PocketLauncher.exe` on your PC. It installs for the current user (no administrator rights
   required), registers itself to start with Windows, and opens the settings page with a QR code.

   Because the application is not yet code-signed, Windows SmartScreen may display "Windows protected
   your PC". Select **More info**, then **Run anyway**.
2. Scan the QR code with your phone camera. The phone app opens and is paired automatically.
3. Add the phone app to your home screen: on iPhone use **Share > Add to Home Screen**; on Android use
   the browser menu and select **Install app**.
4. Open the app, select **Connect**, and use the buttons.

## Default buttons

| Button      | Tap                               | Double-tap                       |
|-------------|-----------------------------------|----------------------------------|
| YouTube     | Opens YouTube in a new tab        | Closes the current browser tab   |
| Discord     | Starts Discord                    | -                                |
| Steam       | Starts Steam                      | -                                |
| Riot Client | Starts Riot Client                | -                                |

Applications that are not detected automatically can be located with **Browse** on the settings page.
Additional website and program buttons can be added there as well.

## Security

- **Fixed actions only.** The phone sends only a button identifier. It cannot send file paths, URLs or
  commands. Script file types (`.bat`, `.cmd`, `.ps1`, `.vbs` and similar) cannot be used as targets.
- **End-to-end encryption.** The phone and PC share a 256-bit key, delivered through the QR code, that
  never leaves the two devices. All messages are encrypted and authenticated with AES-256-GCM and
  protected against replay. The relay server forwards sealed messages and can neither read nor forge them.
- **No inbound connections.** The PC opens a single outbound connection to the relay. No ports are opened
  on your network.
- **Revocation.** Select **Unpair all phones** from the tray menu to generate a new key. Previously paired
  devices stop working immediately.
- **Local settings page.** The settings page is served only on `127.0.0.1` and requires a per-session
  token.

The full protocol is documented in [SPEC.md](SPEC.md).

## Usage

- **Tray menu:** Open settings, Pause/Resume, Unpair all phones, Check for updates, Quit.
- **Settings page:** rename, enable, disable and reorder buttons; choose the double-tap action; add
  website or program buttons; view the pairing QR code.
- **Uninstall:** Windows Settings > Apps > Installed apps > PocketLauncher > Uninstall.

## Requirements

- Windows 10 or 11 (64-bit)
- A phone with a current browser (iOS Safari or Android Chrome)
- The PC must be powered on and connected to the internet

## Architecture

```
Phone app  --wss-->  Relay (Cloudflare Worker)  <--wss--  PocketLauncher.exe
           end-to-end encrypted; the relay only forwards sealed messages
```

| Directory | Contents |
|-----------|----------|
| `agent/`  | Windows tray application (Go, single executable) |
| `web/`    | Phone application (static PWA, hosted on GitHub Pages) |
| `relay/`  | Relay server (Cloudflare Worker with Durable Objects) |
| `SPEC.md` | Protocol and security specification |

## Building from source

```powershell
# Windows application -> agent/dist/PocketLauncher.exe
cd agent; ./build.ps1

# Relay (requires a Cloudflare account)
cd relay; npm install; npx wrangler login; npm run deploy
```

The phone application is deployed to GitHub Pages automatically on every push to `main`.

Releases are created by pushing a version tag (for example `v0.1.0`). The release workflow builds the
executable using the repository variables `RELAY_URL` and `WEB_APP_URL` and attaches it, with a
`SHA256SUMS.txt` file, to the GitHub release.

## License

MIT. See [LICENSE](LICENSE).
