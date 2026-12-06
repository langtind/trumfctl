# Reference

trumf.no as it was observed. The client in `internal/trumf` is written from this directory and never from a guess. Shapes only: no tokens, and nothing that identifies a real person.

## Verified

2026-12-06, with a real account that had no purchases yet:

- **trumf.no is Next.js with Auth.js v5.** `GET /api/auth/providers` lists one provider, `trumf-personal`, an OAuth provider for `id.trumf.no` (Duende IdentityServer: PKCE, phone number, password and an SMS code, scope with `offline_access`). The token exchange happens on Trumf's server, so a tool cannot do the login itself.
- **The login is a cookie.** After a browser login, `www.trumf.no` holds `__Secure-authjs.session-token.0` and `.1` (an encrypted JWE, about 4.5 kB, split in chunks), with an expiry one year ahead. `id.trumf.no` holds `idsrv`, `idsrv.session` and `trumfid.smscode.rememberme`, which trumfctl does not need.
- **`GET /api/auth/session`** with the session cookie answers `{user, expires, provider, accessToken, idToken, isOrganization, memberId, accessTokenExpired}`. `accessToken` is a JWT from `https://id.trumf.no`, `client_id` `trumf`, that lasts one hour. Without a cookie it answers `null`.
- **Every session request renews the login.** The answer sets both session cookie chunks anew, with an expiry moved to now plus one year, and `expires` moves with it. `trumfctl refresh` twice in a row moved `renewableUntil` both times.
- **trumf.no renews the access token itself.** 2026-12-07, six minutes after the access token had run out, `GET /api/auth/session` with the stored cookie answered a new access token for another hour and `accessTokenExpired: false`. `purchases` and `refresh` worked as before.
- **The bearer token works on `https://platform-rest-prod.ngdata.no`**: `GET /trumf/husstand/saldo` answers 200.
- **The old receipt API is gone.** `GET /trumf/husstand/transaksjoner` (with or without `felter`, `fra`, `til`, `format=crm`) and `GET /trumf/husstand/transaksjoner/detaljer/{batchid}` answer 404 `{"message":"That route does not exist: ...","code":...}`, on `platform-rest-prod.ngdata.no` and on `api.ngdata.no`.
- **Receipts are rendered on the server.** The config in the page says `transactionHistoryUrl: /trumf-profil/kvitteringer` and `useTransactionDetailsPage: true`. The web client's scripts call no receipt API; the list is in the React Server Components payload of the page.
- **`GET /trumf-profil/kvitteringer` with `RSC: 1`** answers 307 to `?_rsc`, which answers the payload. With no purchases it says "Vi fant ingen historikk i denne perioden". Without a login the page answers too, without the profile.
- **`GET /trumf-profil/kvitteringer/<id>` with `RSC: 1`** for an id that does not exist answers 200 with "Kunne ikke finne transaksjonsdetaljer for kvitteringen." trumfctl reports that as not found.

## Reported by others

- [palhatlem/grocious](https://github.com/palhatlem/grocious) (AGPL-3.0, read for facts only, no code taken), 2026-09: the list in the receipt page payload is a list of objects with `batchId`, `belop`, `beskrivelse`, `harKvittering`, `bonus` and `bonusberegningTidspunkt`. The page of one purchase holds `purchaseDetails` with `batchId`, `transaksjonsTidspunkt` and `varelinjer[]`, each with `produktBeskrivelse`, `ean` (`"$undefined"` when there is none), `antall`, `enhetsType`, `belop`, `bonus` and `momsProsent`. The page itself wants `transactionType`, `timestamp` and `description` from the list link to show the receipt, but `purchaseDetails` is in the payload with the id alone. Four in 165 purchases had no receipt.
- [ttyridal/trumf-data-fetch](https://github.com/ttyridal/trumf-data-fetch) (BSD-2), 2019: the old JSON API with `vareTekst`, `ean`, `antall`, `belop` per line. That API is gone, see above.

## Unverified

Keep decoding lenient for these. Check them with `trumfctl purchases --json` and `trumfctl receipt <id> --raw | ~/Developer/Private/ctlkit/scripts/json-shape` after the first purchase.

- The field names above, and whether `belop` and `antall` are numbers or strings. The client takes both, also with a decimal comma.
- Whether the list is all of the last twelve months in one payload, or paged.
- How a deposit (pant) and a discount look on a receipt. The client takes a line whose text holds "PANT" as a deposit, and a negative line as a discount, and reads `rabatt` and `enhetsPris` if they are there.
- How long the login lasts unused. The cookie says a year.
