import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';
import 'package:revpay_connect/core/theme.dart';
import 'package:revpay_connect/widgets/common.dart';
import 'package:revpay_connect/widgets/result_screen.dart';

/// Home → Form → (form replaced by) Result. Leaving the result must land on
/// Home, the page before the form.
GoRouter _router() => GoRouter(routes: [
      GoRoute(path: '/', builder: (_, _) => const Scaffold(body: Text('Home page'))),
      GoRoute(
        path: '/form',
        builder: (context, _) => Scaffold(
          body: TextButton(
            onPressed: () => showResult(context, const ResultArgs(title: 'Saved', message: 'All done.'), replace: true),
            child: const Text('Submit'),
          ),
        ),
      ),
      GoRoute(path: '/result', builder: (_, s) => ResultScreen(args: s.extra as ResultArgs)),
    ]);

Future<GoRouter> _atResult(WidgetTester tester) async {
  final router = _router();
  await tester.pumpWidget(MaterialApp.router(theme: buildTheme(), routerConfig: router));
  router.push('/form');
  await tester.pumpAndSettle();
  await tester.tap(find.text('Submit'));
  await tester.pumpAndSettle();
  expect(find.text('Saved'), findsOneWidget);
  return router;
}

void main() {
  testWidgets('result screen: back arrow returns to the page before the form', (tester) async {
    await _atResult(tester);
    await tester.tap(find.byTooltip('Back'));
    await tester.pumpAndSettle();
    expect(find.text('Home page'), findsOneWidget);
  });

  testWidgets('result screen: Done returns to the page before the form', (tester) async {
    await _atResult(tester);
    await tester.tap(find.text('Done'));
    await tester.pumpAndSettle();
    expect(find.text('Home page'), findsOneWidget);
  });

  testWidgets('result screen: system back returns to the page before the form', (tester) async {
    await _atResult(tester);
    await tester.binding.handlePopRoute();
    await tester.pumpAndSettle();
    expect(find.text('Home page'), findsOneWidget);
  });

  testWidgets('confirm: Cancel returns false, the action button true', (tester) async {
    late BuildContext ctx;
    await tester.pumpWidget(MaterialApp(
      theme: buildTheme(),
      home: Builder(builder: (c) {
        ctx = c;
        return const Scaffold();
      }),
    ));
    var answer = confirm(ctx, title: 'Issue?', message: 'Sure?', action: 'Issue', details: const [('Total', 'KES 10')]);
    await tester.pumpAndSettle();
    expect(find.text('KES 10'), findsOneWidget);
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(await answer, isFalse);

    answer = confirm(ctx, title: 'Issue?', message: 'Sure?', action: 'Issue');
    await tester.pumpAndSettle();
    await tester.tap(find.text('Issue'));
    await tester.pumpAndSettle();
    expect(await answer, isTrue);
  });
}
