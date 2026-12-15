/// Build-time settings. Pass the API address with
/// `flutter run --dart-define=API_URL=https://api.example.com`.
/// It can also be changed on the sign-in screen (saved on the device).
const String defaultApiUrl = String.fromEnvironment('API_URL', defaultValue: 'http://10.0.2.2:8000');

const String appName = 'Revpay Connect';

/// Shown in More. Kept equal to the pubspec version by test/version_test.dart.
const String appVersion = '2.6.0';

const String supportEmail = 'support@revpay.co.ke';
const String supportPhone = '+254 700 000 000';
const String website = 'https://revpay.co.ke';
