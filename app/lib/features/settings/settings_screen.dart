import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/config.dart';
import '../../core/format.dart';
import '../../core/providers.dart';
import '../../core/theme.dart';
import '../../widgets/common.dart';

class SettingsScreen extends ConsumerWidget {
  const SettingsScreen({super.key});

  Future<void> _export(BuildContext context, WidgetRef ref) async {
    final range = await showDateRangePicker(
      context: context,
      firstDate: DateTime(2020),
      lastDate: DateTime.now(),
      initialDateRange: DateTimeRange(start: DateTime.now().subtract(const Duration(days: 30)), end: DateTime.now()),
      helpText: 'Invoices to export',
    );
    if (range == null || !context.mounted) return;
    if (!await confirm(context,
        title: 'Export invoices?',
        message: 'An Excel file of these invoices will be created for you to share.',
        action: 'Export',
        details: [('From', dateOnly(range.start)), ('To', dateOnly(range.end))])) {
      return;
    }
    if (!context.mounted) return;
    await runAction(context, () async {
      final file = await ref.read(repoProvider).exportExcel(from: apiDay(range.start), to: apiDay(range.end));
      if (context.mounted) await shareFile(context, file, text: 'Invoices export');
      return null;
    });
  }

  Future<void> _signOut(BuildContext context, WidgetRef ref) async {
    if (await confirm(context, title: 'Sign out?', message: 'You will need your password to sign in again.', action: 'Sign out')) {
      await ref.read(sessionProvider.notifier).signOut();
    }
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final user = ref.watch(sessionProvider).value;
    final company = user?.company;
    final unread = ref.watch(notificationsProvider).value?.unread ?? 0;

    return Scaffold(
      appBar: AppBar(
        centerTitle: false,
        toolbarHeight: 64,
        title: const Text('More', style: TextStyle(fontSize: 26, fontWeight: FontWeight.w700)),
      ),
      body: ListView(padding: const EdgeInsets.fromLTRB(20, 4, 20, 32), children: [
        Material(
          color: AppColors.brand,
          borderRadius: BorderRadius.circular(24),
          child: InkWell(
            borderRadius: BorderRadius.circular(24),
            onTap: () => context.push('/settings/profile'),
            child: Padding(
              padding: const EdgeInsets.all(18),
              child: Row(children: [
                CircleAvatar(
                  radius: 28,
                  backgroundColor: Colors.white,
                  child: Text(user?.initials ?? '?', style: const TextStyle(color: AppColors.brand, fontWeight: FontWeight.w700, fontSize: 18)),
                ),
                const SizedBox(width: 14),
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                    Text(user?.fullName ?? '', style: const TextStyle(color: Colors.white, fontWeight: FontWeight.w700, fontSize: 17)),
                    const SizedBox(height: 2),
                    Text(user?.email ?? '', maxLines: 1, overflow: TextOverflow.ellipsis, style: const TextStyle(color: Colors.white60, fontSize: 13)),
                    if (company != null)
                      Text('${company.name} · ${company.tin}',
                          maxLines: 1, overflow: TextOverflow.ellipsis, style: const TextStyle(color: Colors.white60, fontSize: 13)),
                  ]),
                ),
                const Icon(Icons.chevron_right_rounded, color: Colors.white54),
              ]),
            ),
          ),
        ),
        const SizedBox(height: 26),
        MenuGroup(title: 'Business', children: [
          MenuRow(icon: Icons.swap_horiz_rounded, title: 'Reverse invoice', subtitle: 'Buying from a farmer or seller who can\'t invoice',
              onTap: () => context.push('/invoices/reverse')),
          MenuRow(icon: Icons.storefront_rounded, title: 'Business profile', subtitle: 'Name, phone and address',
              onTap: () => context.push('/settings/profile')),
          MenuRow(icon: Icons.point_of_sale_rounded, title: 'KRA devices', subtitle: 'OSCU and VSCU registration',
              onTap: () => context.push('/settings/devices')),
          MenuRow(
            icon: Icons.notifications_none_rounded,
            title: 'Notifications',
            subtitle: unread > 0 ? '$unread unread' : 'Alerts from KRA and the app',
            onTap: () => context.push('/settings/notifications'),
            trailing: Row(mainAxisSize: MainAxisSize.min, children: [
              if (unread > 0) Badge(backgroundColor: AppColors.error, label: Text('$unread')),
              const Icon(Icons.chevron_right_rounded, color: AppColors.faint),
            ]),
          ),
        ]),
        MenuGroup(title: 'Data', children: [
          MenuRow(icon: Icons.lock_clock_rounded, title: 'Daily reports', subtitle: 'X and Z reports, items sold (PLU)',
              onTap: () => context.push('/reports/daily')),
          MenuRow(icon: Icons.table_view_rounded, title: 'Export invoices', subtitle: 'Excel file for your accountant',
              onTap: () => _export(context, ref)),
          MenuRow(icon: Icons.cloud_upload_outlined, title: 'Send queued invoices', subtitle: 'For VSCU devices',
              onTap: () async {
                if (await confirm(context,
                        title: 'Send queued invoices?',
                        message: 'Invoices saved on VSCU devices while offline will be sent to KRA now.',
                        action: 'Send now') &&
                    context.mounted) {
                  await runAction(context, () => ref.read(repoProvider).vscuSync());
                }
              }),
        ]),
        MenuGroup(title: 'Integrations', children: [
          MenuRow(icon: Icons.upload_file_rounded, title: 'Import invoices', subtitle: 'Many at once from Excel or CSV',
              onTap: () => context.push('/settings/import/invoices')),
          MenuRow(icon: Icons.inventory_2_outlined, title: 'Import items', subtitle: 'Your catalogue from Excel or CSV',
              onTap: () => context.push('/settings/import/items')),
          MenuRow(icon: Icons.code_rounded, title: 'Developer API', subtitle: 'Connect your till, ERP or online shop',
              onTap: () => context.push('/settings/developer')),
        ]),
        MenuGroup(title: 'Support', children: [
          MenuRow(icon: Icons.support_agent_rounded, title: 'Help & support', subtitle: 'FAQs and contacts',
              onTap: () => context.push('/settings/help')),
          MenuRow(icon: Icons.dns_outlined, title: 'Server', subtitle: ref.read(apiProvider).baseUrl),
        ]),
        MenuGroup(children: [
          MenuRow(icon: Icons.logout_rounded, title: 'Sign out', danger: true, onTap: () => _signOut(context, ref)),
        ]),
        const Center(child: Text('$appName · version $appVersion', style: TextStyle(color: AppColors.muted, fontSize: 12))),
      ]),
    );
  }
}
