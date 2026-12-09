# What changed from the first version

The old Go app (controllers, models, utils, templates) is replaced. Problems found in it and how they were fixed:

| Problem in the old code | Fix |
|---|---|
| Card number, expiry and CVV were sent to our server, and a function stored card numbers in the database | Removed. Card gifts go through PayPal's hosted page. No card data is collected or stored |
| The donate handler replied "success" before validating, called PayPal twice, and used a nil database | Rewritten: validate, record, call the provider once, report the real outcome |
| PayPal client ID and secret, and raw request bodies, were logged | Logging records method, path, status and time only |
| Dockerfile copied `.env` into the image | `.env` is git-ignored and passed at runtime; the image holds no secrets |
| `PAYPAL_SECRET` in `.envexample` vs `PAYPAL_CLIENT_SECRET` in code | One documented list in `.env.example` |
| CORS allowed every origin | Same-origin by default; an allow-list only if configured |
| M-Pesa was a console print, Visa sent an empty body | Real Daraja STK push with callback handling. Visa/cards via PayPal |
| Amounts as floats | Integer cents, at most two decimals, limits enforced |
| No tests | Unit and flow tests, run with the race detector |
