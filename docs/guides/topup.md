# Topping up with hosted checkout

`loopctl topup` funds a LoopControl account through hosted Stripe checkout. It
reads the funding menu from `GET /api/billing/funding_envelope` (an HTTP 402
response), creates the top-up with `POST /api/billing/topups`, prints the
checkout URL, and follows `GET /api/billing/pending_purchases/:id` until the
URL is available. Select the account you want to fund by passing its named
context.

```sh
loopctl --context <account-context> topup
loopctl --context <account-context> topup --product subscription
loopctl --context <account-context> topup --json
```

Open the printed URL in a browser to complete payment. With `--json` the
command prints `{"product": "topup", "rail": "human_link", "url": "..."}`.

If a request returns HTTP 401, check the active LoopControl API token and
confirm that the selected context points to the intended account.
