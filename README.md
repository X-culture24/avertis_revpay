# Revpay Connect

KRA eTIMS invoicing: a Go API (`backend/`) and a Flutter mobile app (`app/`), set in Lexend, black and white.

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

The API listens on `127.0.0.1:8095`. Expose it with an nginx site that proxies a domain to that port and has a TLS certificate.

To roll back, set `REVPAY_IMAGE=ghcr.io/x-culture24/avertis_revpay-backend:<sha>` in `.env` and run `docker compose up -d`.
