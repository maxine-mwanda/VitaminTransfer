# Vitamin Transfer

Website and donation backend for Vitamin Transfer (ASAL Food Security & Nutrition).

- `web/`  the public site, built with Hugo from the client brief (see `web/README.md`).
- `cmd/server`, `internal/`  a Go server that serves the built site and the API behind it:
  donations (M-Pesa and PayPal/card), contact form, newsletter. Standard library only, no third-party modules.

## Run locally
    make web                 # builds web/public
    cp .env.example .env     # fill in what you have; everything is optional for a first run
    set -a; . ./.env; set +a
    go run ./cmd/server      # http://localhost:8080

With no gateway keys the site, contact form and newsletter work, and donating shows
"not available yet". Check `GET /api/health` to see which integrations are switched on.

## Tests
    make test                # go vet + go test -race

The tests run the real M-Pesa and PayPal clients against local fake servers, and the full donation
flows (success, cancel, failure, duplicate callbacks, amount mismatch) against fake gateways.

## API
| Method | Path | Purpose |
|---|---|---|
| POST | `/api/donate` | `{name,email,amount,method:"mpesa"\|"card",phone?}`. M-Pesa returns `202 {donationId}`; card returns `{redirectUrl}` to PayPal |
| GET | `/api/donations/{id}/status` | `pending`, `paid`, `failed`, `cancelled`, `review`. The site polls this after an M-Pesa prompt |
| POST | `/api/mpesa/callback/{secret}` | Safaricom calls this when the donor answers the phone prompt |
| GET | `/api/paypal/return`, `/api/paypal/cancel` | PayPal sends the donor back here; the server captures the payment |
| POST | `/api/contact`, `/api/newsletter` | Forms |
| GET | `/api/health` | Which integrations are configured |

## Going live: M-Pesa
1. Create an app at developer.safaricom.co.ke. For testing use the sandbox shortcode and the passkey Safaricom gives you.
2. `PUBLIC_BASE_URL` must be a public https address, because Safaricom calls your callback URL. Locally use a tunnel such as ngrok.
3. Set `MPESA_CALLBACK_SECRET` to a long random value. Daraja does not sign callbacks, so the secret in the URL plus the checks below are what protect it.
4. For production the client needs an approved Paybill or Till and to complete Safaricom's Go Live process, then `MPESA_ENV=production`.

## Going live: PayPal (cards)
Create a REST app in the PayPal developer dashboard, set `PAYPAL_*`, use `PAYPAL_ENV=live` for real money.
PayPal does not support Kenya shillings, so card and PayPal gifts are in US dollars and M-Pesa gifts are in KES. The site switches currency with the payment method.

## Deploy
`docker compose up -d --build` builds the site and server into one small image. Put it behind HTTPS (Caddy, nginx or your host's proxy)
and set `TRUST_PROXY=true`. Donations, messages and subscribers live in the `donations` volume at `/data/store.json`. Back it up.

## What the server checks
- Card details never touch this server: PayPal's page collects them.
- A donation only becomes `paid` if the provider says it succeeded **and** the amount matches. Mismatches go to `review` and email the admin.
- Callbacks and PayPal returns are idempotent: a repeat or a page refresh does not capture twice or send a second receipt.
- Request bodies are size-limited and strictly validated, names and subjects cannot inject email headers, and amounts are held in cents.
- Rate limits per IP, security headers and a strict Content-Security-Policy, no CORS unless `ALLOWED_ORIGINS` is set.
- Logs never contain request bodies, query strings or secrets. Internal error text is never sent to the browser.

## Not done yet
- Monthly giving: needs a recurring gateway (Pesapal, Flutterwave, IntaSend or PayPal subscriptions). The option is shown as "soon"; the server rejects it until `RECURRING_ENABLED=true`.
- Storage is a JSON file with atomic writes. That is fine for a small organisation, but move to PostgreSQL if volume grows: only the `store.Store` interface needs a new implementation.
- No admin screen yet. Read `data/store.json`, or ask for a small admin page.
