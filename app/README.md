# Revpay Connect (Flutter)

The mobile app for issuing KRA eTIMS invoices. It talks to the Go API in `../backend`.

## Run

```sh
flutter pub get
# Android emulator (10.0.2.2 is the host machine):
flutter run --dart-define=API_URL=http://10.0.2.2:8000
# A real phone: use your computer's LAN address or the deployed HTTPS API.
flutter run --dart-define=API_URL=https://api.example.com
```

The server address can also be changed from the sign-in screen (server icon, top right).
Release builds on Android only allow HTTPS; debug builds also allow plain HTTP.

## Check

```sh
flutter analyze
flutter test
flutter build apk --release --dart-define=API_URL=https://api.example.com
```

## Layout

- `lib/core` – API client (token refresh), session, router, theme, formatting
- `lib/models` – the API's JSON as Dart classes
- `lib/features` – screens: auth, dashboard, invoices (list, create, details, receipt), reports, settings (profile, devices, notifications, help)
- `lib/widgets` – shared pieces (status chips, ⋮ actions menu, empty and error states, file sharing)
