# PocketLauncher

Open apps on your Windows PC from your phone â€” from anywhere.

Tap **YouTube** â†’ a new YouTube tab opens on your PC. Tap again â†’ another tab. Double-tap â†’ the current
tab closes. Tap **Discord**, **Steam** or **Riot Client** â†’ it launches. Add your own buttons too.

## Get it

| Device | Link |
|--------|------|
| ðŸ’» Windows PC | **[Download PocketLauncher.exe](https://github.com/Q9Kawaii/pocket-launcher/releases/latest/download/PocketLauncher.exe)** |
| ðŸ“± Phone      | **[Open the phone app](https://q9kawaii.github.io/pocket-launcher/)** |

## Setup (1 minute)

1. Run `PocketLauncher.exe` on your PC. It installs itself (no admin needed), starts with Windows, and
   shows a QR code.
   > Windows may show **"Windows protected your PC"** because the app is new and not code-signed yet.
   > Click **More info â†’ Run anyway**.
2. Scan the QR code with your phone camera. The phone app opens, already paired.
3. Tap **Share â†’ Add to Home Screen** (iPhone) or **â‹® â†’ Install app** (Android).
4. Tap **Connect** and press a button.

## Is it safe?

- **The phone can only press buttons you set up on your PC.** It can never send a file path, a URL or a
  command. Script files (`.bat`, `.ps1`, â€¦) are blocked.
- **End-to-end encrypted.** Phone and PC share a secret key (inside the QR code) that never leaves your
  devices. Messages pass through a small relay server that can't read them and can't fake them.
- **No open ports.** Your PC only makes an outbound connection; nothing on the internet can connect to it.
- **Lost your phone?** Tray icon â†’ **Unpair all phones**. The old key stops working instantly.
- Open source â€” read every line in this repo.

## Using it

- **Tray icon** (bottom-right of the taskbar): Open settings Â· Pause Â· Unpair all phones Â· Check for
  updates Â· Quit.
- **Settings page**: rename buttons, turn them on/off, **Browseâ€¦** to point a button at an app that
  wasn't found automatically, add website or program buttons, set what double-tap does.
- **Uninstall**: Windows Settings â†’ Apps â†’ PocketLauncher â†’ Uninstall.

## How it works

```
Phone web app â”€â”€wssâ”€â”€â–º  Relay (Cloudflare Worker)  â—„â”€â”€wssâ”€â”€  PocketLauncher.exe (tray app)
        AES-256-GCM encrypted end to end â€” the relay only forwards sealed messages
```

| Folder   | What |
|----------|------|
| `agent/` | Windows tray app (Go, single small `.exe`) |
| `web/`   | Phone app (static PWA, hosted on GitHub Pages) |
| `relay/` | Relay server (Cloudflare Worker + Durable Object, free tier) |
| `SPEC.md`| Protocol and security details |

## Build it yourself

```powershell
# PC app
cd agent; ./build.ps1          # â†’ agent/dist/PocketLauncher.exe

# Relay (needs a free Cloudflare account)
cd relay; npm install; npx wrangler login; npm run deploy

# Phone app: any static host; GitHub Pages deploys web/ automatically on push to main.
```

Releases: push a tag like `v0.1.0`. GitHub Actions builds the `.exe` using the repo variables
`RELAY_URL` (e.g. `wss://pocketlauncher-relay.<you>.workers.dev`) and `WEB_APP_URL`.

## License

MIT
