// Renders the README screenshots without a phone or emulator.
//
//   cd app && flutter test screenshots --update-goldens
//
// The screens are drawn by the real app widgets, fed with fixtures.json (the
// responses of a local API in mock-KRA mode with a demo business). The PNGs
// are written to ../docs/screenshots/.
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:revpay_connect/core/api.dart';
import 'package:revpay_connect/core/providers.dart';
import 'package:revpay_connect/features/onboarding/splash_screen.dart';
import 'package:revpay_connect/features/integrations/import_screen.dart';
import 'package:revpay_connect/core/router.dart';
import 'package:revpay_connect/core/theme.dart';
import 'package:revpay_connect/features/auth/register_screen.dart';
import 'package:revpay_connect/features/onboarding/onboarding_screen.dart';
import 'package:revpay_connect/main.dart';
import 'package:revpay_connect/widgets/result_screen.dart';
import 'package:shared_preferences/shared_preferences.dart';

final Map<String, dynamic> fixtures =
    (jsonDecode(File('screenshots/fixtures.json').readAsStringSync()) as Map).cast<String, dynamic>();

class _Tokens implements TokenStore {
  _Tokens(this.signedIn);
  final bool signedIn;
  @override
  Future<Tokens?> read() async => signedIn ? const Tokens('a', 'r') : null;
  @override
  Future<void> write(Tokens tokens) async {}
  @override
  Future<void> clear() async {}
}

/// Answers every request from fixtures.json.
class _FixtureApi extends ApiClient {
  _FixtureApi(TokenStore t) : super(baseUrl: 'http://45.140.200.22:8095', tokens: t);

  @override
  Future<Map<String, dynamic>> send(String method, String path,
      {Object? body, Map<String, dynamic>? query, bool auth = true}) async {
    final key = path
        .replaceFirst(RegExp(r'^/invoices/[0-9a-f-]{36}/'), '/invoices/ID/')
        .replaceFirst(RegExp(r'^/reports/z/[0-9a-f-]{36}/'), '/reports/z/ID/');
    final v = fixtures['$method $key'] ?? fixtures[key];
    if (v == null) throw ApiException('No fixture for $path');
    return (v as Map).cast<String, dynamic>();
  }
}

Future<void> _loadFonts() async {
  final lexend = FontLoader('Lexend');
  for (final w in ['Light', 'Regular', 'Medium', 'SemiBold', 'Bold', 'ExtraBold']) {
    lexend.addFont(rootBundle.load('assets/fonts/Lexend-$w.ttf'));
  }
  await lexend.load();
  final exe = Platform.resolvedExecutable; // …/flutter/bin/cache/artifacts/engine/<os>/flutter_tester
  final sdk = exe.substring(0, exe.indexOf('/bin/cache/'));
  final icons = File('$sdk/bin/cache/artifacts/material_fonts/MaterialIcons-Regular.otf');
  final loader = FontLoader('MaterialIcons')..addFont(Future.value(ByteData.sublistView(icons.readAsBytesSync())));
  await loader.load();
  // API keys and secrets are shown in 'monospace'; the test engine has none, so use the Mac's.
  final mono = File('/System/Library/Fonts/SFNSMono.ttf');
  if (mono.existsSync()) {
    await (FontLoader('monospace')..addFont(Future.value(ByteData.sublistView(mono.readAsBytesSync())))).load();
  }
}

Future<ProviderContainer> _app(WidgetTester tester, {bool signedIn = true}) async {
  // ignore: invalid_use_of_visible_for_testing_member
  SharedPreferences.setMockInitialValues({});
  final prefs = await SharedPreferences.getInstance();
  tester.view.physicalSize = const Size(1170, 2532); // 390 × 844 at 3×
  tester.view.devicePixelRatio = 3;
  final tokens = _Tokens(signedIn);
  final container = ProviderContainer(overrides: [
    prefsProvider.overrideWithValue(prefs), splashDurationProvider.overrideWithValue(Duration.zero),
    tokenStoreProvider.overrideWithValue(tokens),
    apiProvider.overrideWithValue(_FixtureApi(tokens)),
  ]);
  await tester.pumpWidget(UncontrolledProviderScope(container: container, child: const RevpayApp()));
  await tester.pumpAndSettle();
  return container;
}

Future<void> _shot(WidgetTester tester, String name) async {
  await tester.pumpAndSettle();
  await expectLater(find.byType(RevpayApp), matchesGoldenFile('../../docs/screenshots/$name.png'));
}

/// Shows [child] alone (no router), with its photos decoded first.
Future<void> _alone(WidgetTester tester, Widget child) async {
  SharedPreferences.setMockInitialValues({}); // ignore: invalid_use_of_visible_for_testing_member
  final prefs = await SharedPreferences.getInstance();
  tester.view.physicalSize = const Size(1170, 2532);
  tester.view.devicePixelRatio = 3;
  await tester.pumpWidget(ProviderScope(
    overrides: [prefsProvider.overrideWithValue(prefs), splashDurationProvider.overrideWithValue(Duration.zero)],
    child: MaterialApp(debugShowCheckedModeBanner: false, theme: buildTheme(), home: child),
  ));
  await tester.runAsync(() async {
    for (final e in find.byType(Image).evaluate()) {
      await precacheImage((e.widget as Image).image, e);
    }
  });
  await tester.pumpAndSettle();
}

Future<void> _shotOf(WidgetTester tester, String name) async {
  await tester.pumpAndSettle();
  await expectLater(find.byType(MaterialApp), matchesGoldenFile('../../docs/screenshots/$name.png'));
}

void main() {
  setUpAll(_loadFonts);

  testWidgets('splash', (tester) async {
    await _alone(tester, const SplashScreen(animate: false));
    await _shotOf(tester, '00-splash');
  });

  for (var i = 0; i < 3; i++) {
    testWidgets('onboarding ${i + 1}', (tester) async {
      await _alone(tester, OnboardingScreen(initialPage: i));
      await _shotOf(tester, '0${i + 1}-onboarding');
    });
  }

  testWidgets('register: you', (tester) async {
    await _alone(tester, const RegisterScreen());
    await tester.enterText(find.byType(TextFormField).at(0), 'Jane Wanjiru');
    await tester.enterText(find.byType(TextFormField).at(1), 'jane@mamamboga.co.ke');
    await tester.enterText(find.byType(TextFormField).at(2), '0712 345 678');
    await tester.enterText(find.byType(TextFormField).at(3), 'Mboga2026!x');
    await _shotOf(tester, '04-register-you');
  });

  testWidgets('register: business', (tester) async {
    await _alone(tester, const RegisterScreen());
    await tester.enterText(find.byType(TextFormField).at(0), 'Jane Wanjiru');
    await tester.enterText(find.byType(TextFormField).at(1), 'jane@mamamboga.co.ke');
    await tester.enterText(find.byType(TextFormField).at(2), '0712 345 678');
    await tester.enterText(find.byType(TextFormField).at(3), 'Mboga2026!x');
    await tester.tap(find.text('Continue'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextFormField).at(0), 'Mama Mboga Supplies Ltd');
    await tester.enterText(find.byType(TextFormField).at(1), 'p051234567x');
    await tester.enterText(find.byType(TextFormField).at(2), 'Moi Avenue, Eldoret');
    await tester.tap(find.text('Retail shop'));
    FocusManager.instance.primaryFocus?.unfocus();
    await _shotOf(tester, '05-register-business');
  });

  testWidgets('sign in', (tester) async {
    await _app(tester, signedIn: false);
    await _shot(tester, '06-sign-in');
  });

  testWidgets('home', (tester) async {
    await _app(tester);
    await _shot(tester, '07-home');
  });

  testWidgets('invoices', (tester) async {
    final c = await _app(tester);
    c.read(routerProvider).go('/invoices');
    await _shot(tester, '08-invoices');
  });

  testWidgets('invoice', (tester) async {
    final c = await _app(tester);
    final id = ((fixtures['/invoices/ID/'] as Map)['data'] as Map)['id'];
    c.read(routerProvider).push('/invoices/$id');
    await _shot(tester, '09-invoice');
  });

  testWidgets('success', (tester) async {
    final c = await _app(tester);
    final inv = (fixtures['/invoices/ID/'] as Map)['data'] as Map;
    c.read(routerProvider).push('/result',
        extra: ResultArgs(
          title: 'Invoice approved',
          // Same invoice as the step-by-step screenshots (15–17, 10).
          message: 'KRA approved your invoice. The receipt is ready to share.\n\n'
              'Sandbox: not a valid tax invoice until your business is approved for KRA production.',
          details: [
            ('Customer', 'Chebet Cafe'),
            ('Amount', 'KES 1,183.20'),
            ('KRA receipt', '${inv['receipt_no'] ?? ''}'),
            ('Invoice no.', '#000005'),
          ],
          primaryLabel: 'View invoice',
          primaryLocation: '/invoices/${inv['id']}',
        ));
    await _shot(tester, '11-success');
  });

  // Issuing an invoice, step by step: empty form, adding an item, the
  // finished form, then the confirmation the Issue button opens.
  testWidgets('new invoice steps', (tester) async {
    final c = await _app(tester);
    c.read(routerProvider).push('/invoices/new');
    await _shot(tester, '15-new-invoice');

    Future<void> add(String name, String qty, String price, {bool shoot = false}) async {
      await tester.tap(find.text('Add item').first);
      await tester.pumpAndSettle();
      await tester.enterText(find.widgetWithText(TextField, 'Item'), name);
      await tester.enterText(find.widgetWithText(TextFormField, 'Quantity'), qty);
      await tester.enterText(find.widgetWithText(TextField, 'Unit price before VAT'), price);
      await tester.pumpAndSettle();
      FocusManager.instance.primaryFocus?.unfocus();
      if (shoot) await _shot(tester, '16-add-item');
      await tester.tap(find.text('Add to invoice'));
      await tester.pumpAndSettle();
    }

    await tester.enterText(find.widgetWithText(TextField, 'Name (optional)'), 'Chebet Cafe');
    await add('Milk 500ml', '12', '55', shoot: true);
    await add('Bread 400g', '6', '60');
    FocusManager.instance.primaryFocus?.unfocus();
    await tester.tap(find.text('Card'));
    await _shot(tester, '17-invoice-ready');

    await tester.tap(find.textContaining('Issue invoice'));
    await _shot(tester, '10-confirm');
  });

  testWidgets('pick items', (tester) async {
    final c = await _app(tester);
    c.read(routerProvider).push('/invoices/new');
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Pick several items'));
    await tester.pumpAndSettle();
    for (final (name, n) in [('Milk 500ml', 12), ('Bread 400g', 6), ('Sugar 2kg', 2)]) {
      final row = find.ancestor(of: find.text(name), matching: find.byType(Row)).first;
      for (var i = 0; i < n; i++) {
        await tester.tap(find.descendant(of: row, matching: find.byTooltip('More')));
        await tester.pump();
      }
    }
    await _shot(tester, '18-pick-items');
  });

  testWidgets('import preview', (tester) async {
    await _app(tester);
    await tester.pumpWidget(const SizedBox()); // drop the router app
    await _alone(
        tester,
        const ImportScreen(kind: ImportKind.invoices, fileName: 'december-sales.xlsx', preview: {
          'dry_run': true, 'ready': 3, 'duplicates': 1, 'errors': 1, 'total': '9831.20',
          'invoices': [
            {'reference': 'POS-1001', 'customer': 'Chebet Cafe', 'items': 2, 'total': '1183.20', 'status': 'ready'},
            {'reference': 'POS-1002', 'customer': 'Walk-in customer', 'items': 1, 'total': '394.40', 'status': 'ready'},
            {'reference': 'INV-2207', 'customer': 'Kipchoge Hardware', 'items': 4, 'total': '8253.60', 'status': 'ready'},
            {'reference': 'POS-0998', 'customer': 'Walk-in customer', 'items': 1, 'total': '63.80', 'status': 'duplicate',
             'error': 'Already issued as #000003'},
            {'reference': 'POS-1003', 'customer': 'Walk-in customer', 'items': 1, 'total': '0', 'status': 'error',
             'error': 'Row 9: Unit price is not a number'},
          ],
          'row_errors': [
            {'row': 9, 'reference': 'POS-1003', 'message': 'Unit price is not a number'}
          ],
        }));
    await _shotOf(tester, '19-import');
  });

  testWidgets('developer api', (tester) async {
    final c = await _app(tester);
    c.read(routerProvider).push('/settings/developer');
    await _shot(tester, '20-developer-api');
  });

  testWidgets('credit note', (tester) async {
    final c = await _app(tester);
    final id = ((fixtures['/invoices/ID/'] as Map)['data'] as Map)['id'];
    c.read(routerProvider).push('/invoices/$id/credit');
    await tester.pumpAndSettle();
    await tester.tap(find.text('Refund (goods returned)'));
    await _shot(tester, '14-credit-note');
  });

  testWidgets('reports', (tester) async {
    final c = await _app(tester);
    c.read(routerProvider).go('/reports');
    await _shot(tester, '12-reports');
  });

  testWidgets('more', (tester) async {
    final c = await _app(tester);
    c.read(routerProvider).go('/settings');
    await _shot(tester, '13-more');
  });

  testWidgets('integrations menu', (tester) async {
    final c = await _app(tester);
    c.read(routerProvider).go('/settings');
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(find.text('Developer API'), 200, scrollable: find.byType(Scrollable).first);
    await tester.drag(find.byType(Scrollable).first, const Offset(0, -260));
    await _shot(tester, '21-integrations');
  });

  testWidgets('import done', (tester) async {
    final c = await _app(tester);
    c.read(routerProvider).push('/result',
        extra: const ResultArgs(
          title: '3 invoices issued',
          message: 'They are on their way to KRA. Follow each one in Invoices; Revpay retries automatically if KRA does not answer.',
          details: [
            ('File', 'december-sales.xlsx'),
            ('Total', 'KES 9,831.20'),
            ('Skipped, already issued', '1'),
          ],
          primaryLabel: 'View invoices',
          primaryLocation: '/invoices',
        ));
    await _shot(tester, '22-import-done');
  });

  testWidgets('new api key', (tester) async {
    final c = await _app(tester);
    c.read(routerProvider).push('/settings/developer');
    await tester.pumpAndSettle();
    await tester.tap(find.text('New key'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField).last, 'Odoo');
    await tester.tap(find.text('Continue'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Create'));
    await tester.pumpAndSettle();
    await _shot(tester, '23-api-key');
  });

  testWidgets('receipt', (tester) async {
    final c = await _app(tester);
    final id = ((fixtures['/invoices/ID/'] as Map)['data'] as Map)['id'];
    c.read(routerProvider).push('/invoices/$id/receipt');
    await _shot(tester, '24-receipt');
  });

  testWidgets('reverse invoice', (tester) async {
    final c = await _app(tester);
    c.read(routerProvider).push('/invoices/reverse');
    await tester.pumpAndSettle();
    final fields = find.byType(TextField);
    await tester.enterText(fields.at(0), 'Wanjiku Farm');
    await tester.enterText(fields.at(1), 'A123456789Z');
    await tester.enterText(fields.at(2), '17');
    FocusManager.instance.primaryFocus?.unfocus();
    await _shot(tester, '25-reverse-invoice');
  });

  testWidgets('daily reports', (tester) async {
    final c = await _app(tester);
    c.read(routerProvider).push('/reports/daily');
    await _shot(tester, '26-x-report');
  });
}
