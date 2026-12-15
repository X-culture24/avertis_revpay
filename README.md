# Revpay Connect

KRA eTIMS invoicing: a Go API (`backend/`) and a Flutter mobile app (`app/`), set in Lexend, black and white.

## Screenshots

| Splash | Welcome 1 | Welcome 2 | Welcome 3 |
|---|---|---|---|
| <img src="docs/screenshots/00-splash.png" width="200"> | <img src="docs/screenshots/01-onboarding.png" width="200"> | <img src="docs/screenshots/02-onboarding.png" width="200"> | <img src="docs/screenshots/03-onboarding.png" width="200"> |

| Register: you | Register: business | Sign in | Home |
|---|---|---|---|
| <img src="docs/screenshots/04-register-you.png" width="200"> | <img src="docs/screenshots/05-register-business.png" width="200"> | <img src="docs/screenshots/06-sign-in.png" width="200"> | <img src="docs/screenshots/07-home.png" width="200"> |

| Invoices | Invoice | Confirm | Invoice approved |
|---|---|---|---|
| <img src="docs/screenshots/08-invoices.png" width="200"> | <img src="docs/screenshots/09-invoice.png" width="200"> | <img src="docs/screenshots/10-confirm.png" width="200"> | <img src="docs/screenshots/11-success.png" width="200"> |

| Credit note | Reports | More |
|---|---|---|
| <img src="docs/screenshots/14-credit-note.png" width="200"> | <img src="docs/screenshots/12-reports.png" width="200"> | <img src="docs/screenshots/13-more.png" width="200"> |

**Logo and splash.** The app logo is the green "rp" mark with the RevPay wordmark (`app/assets/brand/`, from logo option 3), also used for the Android launcher icon. Every launch opens on a white splash where the logo beats like a heart for about two seconds, before onboarding or sign-in.

**Sandbox notices.** Until the server talks to KRA production, every business is shown as sandbox: the home card says "eTIMS sandbox", a Sandbox mode notice explains the four steps to production approval, and the issue confirmation, result screens and invoice pages say that sandbox invoices are tests and not valid for tax.

**Credit notes.** An invoice approved by KRA can be reversed in full or in part (More actions or the Credit note button on the invoice). Choose how many of each item to reverse and KRA's refund reason; the credit note is sent to KRA as receipt type R pointing at the original invoice. The server refuses credit notes for invoices that are not approved, for other credit notes, and beyond what is left to credit. Credit notes show with a minus sign and are deducted from revenue, VAT and the reports.

**Retries.** Each invoice page says where it stands with KRA: waiting (VSCU batches), resending automatically with the attempt number and KRA's last answer, or rejected with KRA's reason and what to fix. Resend works in all three cases, after a confirmation.

**Welcome.** On first launch, three full-screen photos (`app/assets/onboarding/`) under a black shade introduce the app in large type, with the key phrase in bold, in the style of the Gava Mkononi app. Skip jumps to the last page, which offers Create account or I already have an account. It is shown once per phone.

**Registration** takes three short steps, each with a large heading and a progress bar: you (name, email, mobile, password with a strength meter), the business (name, KRA PIN checked and capitalised as you type, town and street, optional business type) and KRA (online OSCU or virtual VSCU, and the device serial now or later). Mobile numbers in any Kenyan form (07…, 01…, +254…) are saved as +254…. The last button reviews everything in a confirmation before the account is created; leaving with details typed asks first.

The home screen puts this month's revenue, VAT and all-time sales on a black card (tap the eye to hide the amounts), with four shortcuts under it: new invoice, invoices, reports and KRA devices. Colour is kept for small status signals only (approved, failed, retrying).

**Confirmations.** Every action that changes data or sends something to KRA asks first, showing what will happen: issuing an invoice (customer, items, payment, total), resending, retrying failed invoices, exporting to Excel, sending queued VSCU invoices, registering, activating, syncing, renaming and removing devices, saving the profile, creating an account, marking all notifications read, clearing notifications and signing out. Leaving a form with unsaved input (new invoice, profile, registration) asks before discarding it.

**Result screens.** Issuing an invoice, registering or activating a device and saving the profile end on a full result screen (approved, saved/pending, or not accepted). Its back arrow, the Done button and the phone's back gesture all return to the page you were on before the form; View invoice opens the invoice in its place.

The screenshots are drawn by the app's own widgets in `flutter test`, without a phone or emulator, from the demo data in `app/screenshots/fixtures.json`. After changing a screen, regenerate them:

```sh
cd app && flutter test screenshots --update-goldens   # writes docs/screenshots/*.png
```

## Deployment status (15 December 2026)

| Part | State |
|---|---|
| API | Deployed on the server (`~/revpay`), commit `c33efc9`, healthy. Updated by `update.sh` from GHCR every minute. |
| Database | PostgreSQL 17 container on the same server, healthy. |
| Public address | `http://45.140.200.22:8095` (the server's IP, plain HTTP; `REVPAY_BIND=0.0.0.0` in `.env`). A domain with HTTPS (planned: `revpay.sdics.tech`) comes later. |
| Android app | APK built with the new design; it points at `http://45.140.200.22:8095`. The address can also be changed on the sign-in screen (server icon). |
| KRA | **Sandbox** (`KRA_USE_MOCK=false`, `KRA_ENVIRONMENT=sandbox`): calls go to `https://etims-api-sbx.kra.go.ke`. `/health` reports `"kra_mode":"sandbox"` (or `mock`, `production`). For production, set `KRA_ENVIRONMENT=production`. |

### Try the app

1. Install the APK on an Android phone (allow installs from unknown sources). Build it with:
   ```sh
   cd app && flutter build apk --release --dart-define=API_URL=http://45.140.200.22:8095
   ```
2. Sign in with the test account **tester@revpay.co.ke** (business "Revpay Test Business", PIN `P000000001T`). The password is shared privately, never in this public repo. Or tap **Register your business** to create your own account.
3. The test business is **pending**: its PIN is not registered on KRA's sandbox, so invoices cannot be issued until a sandbox-registered device is activated under More → KRA devices (see below).

### KRA sandbox

In sandbox mode nothing is simulated: KRA's test servers must recognise the business and the device.

1. Register the business's KRA PIN on the eTIMS sandbox and apply for an OSCU/VSCU device there. KRA issues a device serial number for that PIN and branch (`bhfId`, usually `00`).
2. In the app, register the business with that PIN and serial (or add the device under More → KRA devices). The server calls `selectInitOsdcInfo`, and KRA returns the device's CMC key.
3. Invoices are then signed with the CMC key and sent to KRA's sandbox. A made-up PIN or serial is rejected with `resultCd 901` ("It is not valid device").

To go back to simulated responses, set `KRA_USE_MOCK=true` in `~/revpay/.env` and run `docker compose up -d`. The `.env` from before the switch is kept as `.env.bak-<date>`.

## Layout

| Path | What |
|---|---|
| `backend/` | Go API: chi, pgx, JWT, KRA eTIMS client (mock by default), retry worker, PDF/Excel/receipts |
| `app/` | Flutter app (Android/iOS), Riverpod, go_router, Dio |
| `deploy/` | Docker Compose stack for the server, `.env.example`, `update.sh` |
| `.github/workflows/pipeline.yml` | CI and image publishing |

## Run locally

```sh
cd backend
DEBUG=true DATABASE_URL=postgres://postgres@localhost:5432/revpay?sslmode=disable go run ./cmd/server
# migrations are applied at start-up; GET /health

cd app
flutter run --dart-define=API_URL=http://10.0.2.2:8000
```

Tests: `go test ./...` (set `TEST_DATABASE_URL` for the database tests) and `flutter test`.

## Pipeline

On every push to `main` or `go-flutter`, GitHub Actions:

1. runs `go vet` and `go test` against PostgreSQL;
2. runs `flutter analyze` and `flutter test`, then builds the release APK (artifact `revpay-connect-apk`; set the repository variable `API_URL` to the public API address);
3. builds the API Docker image and pushes `ghcr.io/x-culture24/avertis_revpay-backend:latest` and `:<commit sha>`.

The server has no public SSH, so it pulls instead of being pushed to: `deploy/update.sh` runs from cron every minute, pulls `:latest` and restarts the stack when the image changed.

## Server set-up (once)

```sh
mkdir -p ~/revpay && cd ~/revpay
# copy deploy/docker-compose.yml, deploy/update.sh and deploy/.env.example here
cp .env.example .env && chmod 600 .env   # fill in real secrets
docker compose up -d
( crontab -l; echo '* * * * * ~/revpay/update.sh >> ~/revpay/update.log 2>&1' ) | crontab -
```

The API listens on `127.0.0.1:8095`. Expose it with an nginx site that proxies a domain to that port and has a TLS certificate, or, for testing, set `REVPAY_BIND=0.0.0.0` in `.env` to serve it on the server's IP over plain HTTP.

To roll back, set `REVPAY_IMAGE=ghcr.io/x-culture24/avertis_revpay-backend:<sha>` in `.env` and run `docker compose up -d`.
