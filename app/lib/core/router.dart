import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../features/auth/login_screen.dart';
import '../features/auth/register_screen.dart';
import '../features/dashboard/dashboard_screen.dart';
import '../features/invoices/create_invoice_screen.dart';
import '../features/invoices/credit_note_screen.dart';
import '../features/invoices/invoice_screen.dart';
import '../features/invoices/invoices_screen.dart';
import '../features/invoices/receipt_screen.dart';
import '../features/onboarding/onboarding_screen.dart';
import '../features/onboarding/splash_screen.dart';
import '../features/reports/daily_reports_screen.dart';
import '../features/reports/reports_screen.dart';
import '../features/settings/devices_screen.dart';
import '../features/settings/help_screen.dart';
import '../features/settings/notifications_screen.dart';
import '../features/integrations/developer_screen.dart';
import '../features/integrations/import_screen.dart';
import '../features/settings/profile_screen.dart';
import '../features/settings/settings_screen.dart';

import '../widgets/result_screen.dart';
import 'providers.dart';
import 'theme.dart';

/// Re-runs the router's redirect when the session changes.
class _SessionListenable extends ChangeNotifier {
  _SessionListenable(Ref ref) {
    ref.listen(sessionProvider, (_, _) => notifyListeners());
    ref.listen(splashDoneProvider, (_, _) => notifyListeners());
  }
}

final routerProvider = Provider<GoRouter>((ref) {
  final listenable = _SessionListenable(ref);
  return GoRouter(
    initialLocation: '/',
    refreshListenable: listenable,
    redirect: (context, state) {
      final session = ref.read(sessionProvider);
      final loc = state.matchedLocation;
      final public = loc == '/login' || loc == '/register' || loc == '/welcome';
      if (!ref.read(splashDoneProvider)) return loc == '/splash' ? null : '/splash';
      if (session.isLoading && !session.hasValue) return loc == '/splash' ? null : '/splash';
      final signedIn = session.value != null;
      if (!signedIn) {
        final onboarded = ref.read(prefsProvider).getBool(onboardedKey) ?? false;
        if (!onboarded) return loc == '/welcome' ? null : '/welcome';
        return public ? null : '/login';
      }
      if (public || loc == '/splash') return '/';
      return null;
    },
    routes: [
      GoRoute(path: '/splash', builder: (_, _) => const SplashScreen()),
      GoRoute(path: '/welcome', builder: (_, _) => const OnboardingScreen()),
      GoRoute(path: '/login', builder: (_, _) => const LoginScreen()),
      GoRoute(path: '/register', builder: (_, _) => const RegisterScreen()),
      StatefulShellRoute.indexedStack(
        builder: (context, state, shell) => _Shell(shell: shell),
        branches: [
          StatefulShellBranch(routes: [GoRoute(path: '/', builder: (_, _) => const DashboardScreen())]),
          StatefulShellBranch(routes: [GoRoute(path: '/invoices', builder: (_, _) => const InvoicesScreen())]),
          StatefulShellBranch(routes: [GoRoute(path: '/reports', builder: (_, _) => const ReportsScreen())]),
          StatefulShellBranch(routes: [GoRoute(path: '/settings', builder: (_, _) => const SettingsScreen())]),
        ],
      ),
      GoRoute(path: '/invoices/new', builder: (_, _) => const CreateInvoiceScreen()),
      GoRoute(path: '/reports/daily', builder: (_, _) => const DailyReportsScreen()),
      GoRoute(path: '/reports/daily/z/:id', builder: (_, s) => ZReportScreen(id: s.pathParameters['id']!)),
      GoRoute(path: '/invoices/reverse', builder: (_, _) => const CreateInvoiceScreen(reverse: true)),
      GoRoute(path: '/invoices/:id', builder: (_, s) => InvoiceScreen(id: s.pathParameters['id']!)),
      GoRoute(path: '/invoices/:id/credit', builder: (_, s) => CreditNoteScreen(saleId: s.pathParameters['id']!)),
      GoRoute(path: '/invoices/:id/receipt', builder: (_, s) => ReceiptScreen(id: s.pathParameters['id']!)),
      GoRoute(path: '/settings/profile', builder: (_, _) => const ProfileScreen()),
      GoRoute(path: '/settings/devices', builder: (_, _) => const DevicesScreen()),
      GoRoute(path: '/settings/notifications', builder: (_, _) => const NotificationsScreen()),
      GoRoute(path: '/settings/help', builder: (_, _) => const HelpScreen()),
      GoRoute(path: '/settings/import/invoices', builder: (_, _) => const ImportScreen(kind: ImportKind.invoices)),
      GoRoute(path: '/settings/import/items', builder: (_, _) => const ImportScreen(kind: ImportKind.items)),
      GoRoute(path: '/settings/developer', builder: (_, _) => const DeveloperScreen()),
      GoRoute(path: '/result', builder: (_, s) => ResultScreen(args: s.extra as ResultArgs)),
    ],
  );
});

class _Shell extends StatelessWidget {
  const _Shell({required this.shell});
  final StatefulNavigationShell shell;

  @override
  Widget build(BuildContext context) {
    Widget tab(int i, IconData icon, IconData selected, String label) {
      final on = shell.currentIndex == i;
      return Expanded(
        child: InkResponse(
          onTap: () => shell.goBranch(i, initialLocation: on),
          radius: 36,
          child: Semantics(
            selected: on,
            button: true,
            label: label,
            child: Column(mainAxisSize: MainAxisSize.min, children: [
              Icon(on ? selected : icon, color: on ? AppColors.brand : AppColors.faint, size: 25),
              const SizedBox(height: 3),
              Text(label,
                  style: TextStyle(fontSize: 11, fontWeight: on ? FontWeight.w600 : FontWeight.w400, color: on ? AppColors.brand : AppColors.muted)),
            ]),
          ),
        ),
      );
    }

    return Scaffold(
      body: shell,
      bottomNavigationBar: DecoratedBox(
        decoration: const BoxDecoration(color: Colors.white, border: Border(top: BorderSide(color: AppColors.border))),
        child: SafeArea(
          child: SizedBox(
            height: 66,
            child: Row(children: [
              tab(0, Icons.home_outlined, Icons.home_rounded, 'Home'),
              tab(1, Icons.receipt_long_outlined, Icons.receipt_long_rounded, 'Invoices'),
              Expanded(
                child: Center(
                  child: Tooltip(
                    message: 'New invoice',
                    child: Material(
                      color: AppColors.ink,
                      shape: const CircleBorder(),
                      elevation: 3,
                      child: InkWell(
                        customBorder: const CircleBorder(),
                        onTap: () => context.push('/invoices/new'),
                        child: const SizedBox(width: 54, height: 54, child: Icon(Icons.add_rounded, color: Colors.white, size: 30)),
                      ),
                    ),
                  ),
                ),
              ),
              tab(2, Icons.bar_chart_outlined, Icons.bar_chart_rounded, 'Reports'),
              tab(3, Icons.grid_view_outlined, Icons.grid_view_rounded, 'More'),
            ]),
          ),
        ),
      ),
    );
  }
}
