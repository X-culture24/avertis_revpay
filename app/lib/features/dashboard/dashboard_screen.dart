import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/format.dart';
import '../../core/providers.dart';
import '../../core/theme.dart';
import '../../models/models.dart';
import '../../widgets/common.dart';
import '../invoices/invoice_tile.dart';

/// Whether amounts on the home card are hidden (remembered on the phone).
final hideAmountsProvider = NotifierProvider<_HideAmounts, bool>(_HideAmounts.new);

class _HideAmounts extends Notifier<bool> {
  @override
  bool build() => ref.read(prefsProvider).getBool('hide_amounts') ?? false;

  void toggle() {
    state = !state;
    ref.read(prefsProvider).setBool('hide_amounts', state);
  }
}

class DashboardScreen extends ConsumerWidget {
  const DashboardScreen({super.key});

  Future<void> _refresh(WidgetRef ref) async {
    ref.invalidate(dashboardProvider);
    ref.invalidate(recentInvoicesProvider);
    ref.invalidate(notificationsProvider);
    await ref.read(dashboardProvider.future);
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final user = ref.watch(sessionProvider).value;
    final stats = ref.watch(dashboardProvider);
    final unread = ref.watch(notificationsProvider).value?.unread ?? 0;
    final hour = DateTime.now().hour;
    final greeting = hour < 12 ? 'Good morning' : (hour < 17 ? 'Good afternoon' : 'Good evening');

    return Scaffold(
      body: SafeArea(
        bottom: false,
        child: Column(children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(20, 12, 12, 8),
            child: Row(children: [
              InkWell(
                customBorder: const CircleBorder(),
                onTap: () => context.push('/settings/profile'),
                child: CircleAvatar(
                  radius: 23,
                  backgroundColor: AppColors.ink,
                  child: Text(user?.initials ?? '?', style: const TextStyle(color: Colors.white, fontWeight: FontWeight.w600)),
                ),
              ),
              const SizedBox(width: 12),
              Expanded(
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                  Text(greeting, style: const TextStyle(color: AppColors.muted, fontSize: 13)),
                  Text(user?.fullName.split(' ').first ?? '',
                      maxLines: 1, overflow: TextOverflow.ellipsis, style: const TextStyle(fontSize: 20, fontWeight: FontWeight.w700)),
                ]),
              ),
              IconButton(
                tooltip: 'Notifications',
                style: IconButton.styleFrom(backgroundColor: AppColors.surface, fixedSize: const Size(46, 46)),
                onPressed: () => context.push('/settings/notifications'),
                icon: Badge(
                  isLabelVisible: unread > 0,
                  backgroundColor: AppColors.error,
                  label: Text('$unread'),
                  child: const Icon(Icons.notifications_none_rounded),
                ),
              ),
            ]),
          ),
          Expanded(
            child: AsyncBody(
              value: stats,
              onRetry: () => _refresh(ref),
              data: (s) => RefreshIndicator(
                color: AppColors.ink,
                onRefresh: () => _refresh(ref),
                child: ListView(padding: const EdgeInsets.fromLTRB(0, 8, 0, 32), children: [
                  Padding(padding: const EdgeInsets.symmetric(horizontal: 20), child: _BalanceCard(stats: s, user: user)),
                  const SizedBox(height: 22),
                  Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 12),
                    child: Row(children: [
                      Expanded(child: QuickAction(icon: Icons.add_rounded, label: 'New\ninvoice', onTap: () => context.push('/invoices/new'))),
                      Expanded(
                        child: QuickAction(
                          icon: Icons.receipt_long_rounded,
                          label: 'My\ninvoices',
                          badge: (s['failed_invoices'] as num?)?.toInt() ?? 0,
                          onTap: () => context.go('/invoices'),
                        ),
                      ),
                      Expanded(child: QuickAction(icon: Icons.bar_chart_rounded, label: 'Sales\nreports', onTap: () => context.go('/reports'))),
                      Expanded(child: QuickAction(icon: Icons.point_of_sale_rounded, label: 'KRA\ndevices', onTap: () => context.push('/settings/devices'))),
                    ]),
                  ),
                  if (user?.company?.status == 'pending' || ((s['devices'] as Map?)?['active'] ?? 1) == 0) ...[
                    const SizedBox(height: 18),
                    _Notice(
                      icon: Icons.hourglass_top_rounded,
                      title: 'Device not active',
                      text: 'Activate your KRA device to start issuing invoices.',
                      onTap: () => context.push('/settings/devices'),
                    ),
                  ] else if (((s['failed_invoices'] as num?) ?? 0) > 0) ...[
                    const SizedBox(height: 18),
                    _Notice(
                      icon: Icons.error_outline_rounded,
                      title: '${s['failed_invoices']} invoice${s['failed_invoices'] == 1 ? '' : 's'} need attention',
                      text: 'KRA did not accept them. Tap to review and resend.',
                      onTap: () => context.go('/invoices'),
                    ),
                  ],
                  const SizedBox(height: 18),
                  Padding(padding: const EdgeInsets.symmetric(horizontal: 20), child: _Strip(stats: s)),
                  const SizedBox(height: 26),
                  Padding(
                    padding: const EdgeInsets.fromLTRB(20, 0, 8, 0),
                    child: Row(children: [
                      const Expanded(child: Text('Recent invoices', style: TextStyle(fontSize: 17, fontWeight: FontWeight.w700))),
                      TextButton(onPressed: () => context.go('/invoices'), child: const Text('See all')),
                    ]),
                  ),
                  const _Recent(),
                ]),
              ),
            ),
          ),
        ]),
      ),
    );
  }
}

class _BalanceCard extends ConsumerWidget {
  const _BalanceCard({required this.stats, required this.user});
  final Json stats;
  final User? user;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final hidden = ref.watch(hideAmountsProvider);
    String show(String v) => hidden ? 'KES ••••••' : v;
    final company = user?.company;
    final d = (stats['devices'] as Map?) ?? const {};
    final active = ((d['active'] as num?) ?? 0) > 0;

    return Container(
      padding: const EdgeInsets.fromLTRB(22, 20, 14, 20),
      decoration: BoxDecoration(color: AppColors.ink, borderRadius: BorderRadius.circular(24)),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        Row(children: [
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(company?.name ?? 'Your business',
                  maxLines: 1, overflow: TextOverflow.ellipsis, style: const TextStyle(color: Colors.white, fontWeight: FontWeight.w600)),
              const SizedBox(height: 2),
              Text('KRA PIN ${company?.tin ?? ''}', style: const TextStyle(color: Colors.white54, fontSize: 12, letterSpacing: 0.5)),
            ]),
          ),
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
            decoration: BoxDecoration(color: AppColors.ink2, borderRadius: BorderRadius.circular(20)),
            child: Row(mainAxisSize: MainAxisSize.min, children: [
              Container(
                width: 7,
                height: 7,
                decoration: BoxDecoration(shape: BoxShape.circle, color: active ? AppColors.success : AppColors.warning),
              ),
              const SizedBox(width: 6),
              Text(active ? 'eTIMS live' : 'Not active', style: const TextStyle(color: Colors.white, fontSize: 11.5)),
            ]),
          ),
        ]),
        const SizedBox(height: 26),
        Row(children: [
          const Text('Revenue this month', style: TextStyle(color: Colors.white60, fontSize: 13)),
          const SizedBox(width: 4),
          IconButton(
            tooltip: hidden ? 'Show amounts' : 'Hide amounts',
            visualDensity: VisualDensity.compact,
            onPressed: () => ref.read(hideAmountsProvider.notifier).toggle(),
            icon: Icon(hidden ? Icons.visibility_off_outlined : Icons.visibility_outlined, color: Colors.white60, size: 18),
          ),
        ]),
        FittedBox(
          fit: BoxFit.scaleDown,
          alignment: Alignment.centerLeft,
          child: Text(show(money(toDouble(stats['month_revenue']))),
              style: const TextStyle(color: Colors.white, fontSize: 34, fontWeight: FontWeight.w700, letterSpacing: -0.5)),
        ),
        const SizedBox(height: 20),
        Container(height: 1, color: Colors.white12, margin: const EdgeInsets.only(right: 8)),
        const SizedBox(height: 14),
        Row(children: [
          _figure('VAT collected', show(money(toDouble(stats['total_tax'])))),
          _figure('All-time sales', show(money(toDouble(stats['total_revenue'])))),
        ]),
      ]),
    );
  }

  Widget _figure(String label, String value) => Expanded(
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Text(label, style: const TextStyle(color: Colors.white54, fontSize: 12)),
          const SizedBox(height: 3),
          FittedBox(
            fit: BoxFit.scaleDown,
            alignment: Alignment.centerLeft,
            child: Text(value, style: const TextStyle(color: Colors.white, fontWeight: FontWeight.w600, fontSize: 15)),
          ),
        ]),
      );
}

/// Today / approved rate / pending, in one grey strip.
class _Strip extends StatelessWidget {
  const _Strip({required this.stats});
  final Json stats;

  @override
  Widget build(BuildContext context) {
    Widget cell(String value, String label) => Expanded(
          child: Column(children: [
            Text(value, style: const TextStyle(fontSize: 20, fontWeight: FontWeight.w700)),
            const SizedBox(height: 2),
            Text(label, style: const TextStyle(color: AppColors.muted, fontSize: 12)),
          ]),
        );
    Widget divider() => Container(width: 1, height: 34, color: AppColors.border);
    return Card(
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 16),
        child: Row(children: [
          cell('${stats['today_invoices'] ?? 0}', 'Today'),
          divider(),
          cell('${toDouble(stats['success_rate']).toStringAsFixed(0)}%', 'Approved'),
          divider(),
          cell('${stats['pending_invoices'] ?? 0}', 'Pending'),
        ]),
      ),
    );
  }
}

class _Recent extends ConsumerWidget {
  const _Recent();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final recent = ref.watch(recentInvoicesProvider);
    return recent.when(
      skipLoadingOnRefresh: true,
      loading: () => const Padding(padding: EdgeInsets.all(32), child: Center(child: CircularProgressIndicator(strokeWidth: 2.5))),
      error: (e, _) => Padding(
        padding: const EdgeInsets.all(20),
        child: Text('Could not load invoices: $e', style: const TextStyle(color: AppColors.muted)),
      ),
      data: (list) => list.isEmpty
          ? const Padding(
              padding: EdgeInsets.symmetric(vertical: 28, horizontal: 32),
              child: Text('No invoices yet. Tap + to issue your first one.',
                  textAlign: TextAlign.center, style: TextStyle(color: AppColors.muted)),
            )
          : Column(children: [for (final inv in list) InvoiceTile(inv)]),
    );
  }
}

class _Notice extends StatelessWidget {
  const _Notice({required this.icon, required this.title, required this.text, required this.onTap});
  final IconData icon;
  final String title, text;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.symmetric(horizontal: 20),
        child: Material(
          color: AppColors.surface,
          borderRadius: BorderRadius.circular(18),
          child: InkWell(
            borderRadius: BorderRadius.circular(18),
            onTap: onTap,
            child: Padding(
              padding: const EdgeInsets.all(14),
              child: Row(children: [
                CircleIcon(icon, size: 40, dark: true),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                    Text(title, style: const TextStyle(fontWeight: FontWeight.w600)),
                    const SizedBox(height: 2),
                    Text(text, style: const TextStyle(color: AppColors.muted, fontSize: 12.5)),
                  ]),
                ),
                const Icon(Icons.chevron_right_rounded, color: AppColors.faint),
              ]),
            ),
          ),
        ),
      );
}
