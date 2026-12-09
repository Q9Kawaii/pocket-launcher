# PocketLauncher relay

A tiny Cloudflare Worker + Durable Object that passes encrypted messages between your phone and your PC.
It stores nothing and cannot read or forge messages: everything is encrypted with a key only your phone
and PC know. See `SPEC.md` section 2 for the protocol.

## Run locally

```
npm install
npm run dev      # http://127.0.0.1:8787, WebSocket at ws://127.0.0.1:8787/ws
```

## Deploy (free Cloudflare plan is enough)

```
npx wrangler login
npm run deploy
```

Wrangler prints the worker URL (`https://pocketlauncher-relay.<you>.workers.dev`). Use the `wss://` form
of it as the relay URL when building the PC agent.
