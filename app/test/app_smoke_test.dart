import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:revpay_connect/core/api.dart';
import 'package:revpay_connect/core/providers.dart';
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
  testWidgets('signed out: opens on the sign-in screen, and registration opens', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final prefs = await SharedPreferences.getInstance();
    await tester.binding.setSurfaceSize(const Size(390, 844));
    await tester.pumpWidget(ProviderScope(
      overrides: [prefsProvider.overrideWithValue(prefs), tokenStoreProvider.overrideWithValue(_NoTokens())],
      child: const RevpayApp(),
    ));
    await tester.pumpAndSettle();
    expect(find.text('Welcome back'), findsOneWidget);
    expect(find.text('Sign in'), findsOneWidget);

    await tester.tap(find.text('Register your business'));
    await tester.pumpAndSettle();
    expect(find.text('Your details'), findsOneWidget);
    await tester.tap(find.text('Continue'));
    await tester.pumpAndSettle();
    expect(find.text('Enter your name'), findsOneWidget); // validation stops an empty step
  });
}
