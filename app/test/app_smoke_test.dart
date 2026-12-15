import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:revpay_connect/core/api.dart';
import 'package:revpay_connect/core/providers.dart';
import 'package:revpay_connect/features/onboarding/splash_screen.dart';
import 'package:revpay_connect/main.dart';
import 'package:shared_preferences/shared_preferences.dart';

class _NoTokens implements TokenStore {
  @override
  Future<Tokens?> read() async => null;
  @override
  Future<void> write(Tokens tokens) async {}
  @override
  Future<void> clear() async {}
}

void main() {
  testWidgets('launch: the heartbeat splash comes first, then onboarding', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    await tester.binding.setSurfaceSize(const Size(390, 844));
    await tester.pumpWidget(ProviderScope(
      overrides: [
        prefsProvider.overrideWithValue(prefs),
        splashDurationProvider.overrideWithValue(const Duration(milliseconds: 600)),
        tokenStoreProvider.overrideWithValue(_NoTokens()),
      ],
      child: const RevpayApp(),
    ));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));
    expect(find.byType(SplashScreen), findsOneWidget);
    expect(find.text('KRA eTIMS invoicing'), findsOneWidget);
    await tester.pump(const Duration(milliseconds: 700));
    await tester.pumpAndSettle();
    expect(find.byType(SplashScreen), findsNothing);
    expect(find.text('Next'), findsOneWidget); // onboarding
  });

  testWidgets('first launch: onboarding, Skip, then Create account opens registration', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    await tester.binding.setSurfaceSize(const Size(390, 844));
    await tester.pumpWidget(ProviderScope(
      overrides: [prefsProvider.overrideWithValue(prefs), splashDurationProvider.overrideWithValue(Duration.zero), tokenStoreProvider.overrideWithValue(_NoTokens())],
      child: const RevpayApp(),
    ));
    await tester.pumpAndSettle();
    expect(find.text('Next'), findsOneWidget);
    await tester.tap(find.text('Skip'));
    await tester.pumpAndSettle();
    expect(find.text('I already have an account'), findsOneWidget);
    await tester.tap(find.text('Create account'));
    await tester.pumpAndSettle();
    expect(find.text('Step 1 of 3'), findsOneWidget);
    expect(prefs.getBool('onboarded'), isTrue);
  });

  testWidgets('signed out: opens on the sign-in screen, and registration opens', (tester) async {
    SharedPreferences.setMockInitialValues({'onboarded': true});
    final prefs = await SharedPreferences.getInstance();
    await tester.binding.setSurfaceSize(const Size(390, 844));
    await tester.pumpWidget(ProviderScope(
      overrides: [prefsProvider.overrideWithValue(prefs), splashDurationProvider.overrideWithValue(Duration.zero), tokenStoreProvider.overrideWithValue(_NoTokens())],
      child: const RevpayApp(),
    ));
    await tester.pumpAndSettle();
    expect(find.text('Welcome back'), findsOneWidget);
    expect(find.text('Sign in'), findsOneWidget);

    await tester.tap(find.text('Register your business'));
    await tester.pumpAndSettle();
    expect(find.text('Step 1 of 3'), findsOneWidget);
    await tester.tap(find.text('Continue'));
    await tester.pumpAndSettle();
    expect(find.text('Enter your first and last name'), findsOneWidget); // validation stops an empty step
    expect(find.text('Step 1 of 3'), findsOneWidget);
  });
}
