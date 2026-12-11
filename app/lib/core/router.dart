import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../features/auth/login_screen.dart';
import '../features/auth/register_screen.dart';
import '../features/dashboard/dashboard_screen.dart';
import '../features/invoices/create_invoice_screen.dart';
import '../features/invoices/invoice_screen.dart';
import '../features/invoices/invoices_screen.dart';
import '../features/invoices/receipt_screen.dart';
import '../features/reports/reports_screen.dart';
import '../features/settings/devices_screen.dart';
import '../features/settings/help_screen.dart';
import '../features/settings/notifications_screen.dart';
import '../features/settings/profile_screen.dart';
import '../features/settings/settings_screen.dart';

import '../widgets/logo.dart';
import 'providers.dart';
import 'theme.dart';

/// Re-runs the router's redirect when the session changes.
class _SessionListenable extends ChangeNotifier {
  _SessionListenable(Ref ref) {
    ref.listen(sessionProvider, (_, _) => notifyListeners());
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
      final public = loc == '/login' || loc == '/register';
      if (session.isLoading && !session.hasValue) return loc == '/splash' ? null : '/splash';
      final signedIn = session.value != null;
      if (!signedIn) return public ? null : '/login';
      if (public || loc == '/splash') return '/';
      return null;
    },
    routes: [
      GoRoute(path: '/splash', builder: (_, _) => const _Splash()),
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
      GoRoute(path: '/invoices/:id', builder: (_, s) => InvoiceScreen(id: s.pathParameters['id']!)),
      GoRoute(path: '/invoices/:id/receipt', builder: (_, s) => ReceiptScreen(id: s.pathParameters['id']!)),
      GoRoute(path: '/settings/profile', builder: (_, _) => const ProfileScreen()),
      GoRoute(path: '/settings/devices', builder: (_, _) => const DevicesScreen()),
      GoRoute(path: '/settings/notifications', builder: (_, _) => const NotificationsScreen()),
      GoRoute(path: '/settings/help', builder: (_, _) => const HelpScreen()),
    ],
  );
});

class _Splash extends StatelessWidget {
  const _Splash();

  @override
  Widget build(BuildContext context) => const Scaffold(
        backgroundColor: AppColors.ink,
        body: Center(
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            AppLogo(size: 72, inverse: true),
            SizedBox(height: 18),
            Text('Revpay Connect', style: TextStyle(color: Colors.white, fontSize: 26, fontWeight: FontWeight.w700)),
            SizedBox(height: 6),
            Text('KRA eTIMS invoicing', style: TextStyle(color: Colors.white60)),
            SizedBox(height: 36),
            SizedBox(width: 22, height: 22, child: CircularProgressIndicator(strokeWidth: 2.2, color: Colors.white)),
          ]),
        ),
      );
}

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
              Icon(on ? selected : icon, color: on ? AppColors.ink : AppColors.faint, size: 25),
              const SizedBox(height: 3),
              Text(label,
                  style: TextStyle(fontSize: 11, fontWeight: on ? FontWeight.w600 : FontWeight.w400, color: on ? AppColors.ink : AppColors.muted)),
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
