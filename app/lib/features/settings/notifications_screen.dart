import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/format.dart';
import '../../core/providers.dart';
import '../../core/theme.dart';
import '../../widgets/common.dart';

final _settingsProvider = FutureProvider.autoDispose((ref) => ref.watch(repoProvider).notificationSettings());

class NotificationsScreen extends ConsumerWidget {
  const NotificationsScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final value = ref.watch(notificationsProvider);
    final repo = ref.read(repoProvider);
    Future<void> act(Future<void> Function() f, [String? done]) async {
      if (await runAction(context, f, done: done)) ref.invalidate(notificationsProvider);
    }

    return Scaffold(
      appBar: AppBar(
        title: const Text('Notifications'),
        actions: [
          ActionsMenu(actions: [
            MenuAction('Mark all as read', Icons.done_all, () async {
              if (await confirm(context, title: 'Mark all as read?', message: 'All notifications will be marked as read.', action: 'Mark read')) {
                await act(repo.markAllRead);
              }
            }),
            MenuAction('Notification settings', Icons.tune, () => showModalBottomSheet(
                  context: context,
                  showDragHandle: true,
                  builder: (_) => const _SettingsSheet(),
                )),
            MenuAction('Clear all', Icons.delete_sweep_outlined, () async {
              if (await confirm(context, title: 'Clear all notifications?', message: 'This cannot be undone.', action: 'Clear', destructive: true)) {
                await act(repo.clearNotifications, 'Notifications cleared');
              }
            }, destructive: true),
          ]),
        ],
      ),
      body: AsyncBody(
        value: value,
        onRetry: () => ref.invalidate(notificationsProvider),
        data: (n) => RefreshIndicator(
          onRefresh: () => ref.refresh(notificationsProvider.future),
          child: n.items.isEmpty
              ? ListView(children: const [
                  SizedBox(height: 80),
                  EmptyState(icon: Icons.notifications_none, title: 'No notifications', message: 'KRA rejections and sync problems show up here.'),
                ])
              : ListView.separated(
                  itemCount: n.items.length,
                  separatorBuilder: (_, _) => const Divider(indent: 76, endIndent: 20),
                  itemBuilder: (_, i) {
                    final x = n.items[i];
                    final color = AppColors.error;
                    return Dismissible(
                      key: ValueKey(x.id),
                      direction: DismissDirection.endToStart,
                      background: Container(
                        alignment: Alignment.centerRight,
                        padding: const EdgeInsets.only(right: 20),
                        color: AppColors.error,
                        child: const Icon(Icons.delete_outline, color: Colors.white),
                      ),
                      onDismissed: (_) => act(() => repo.deleteNotification(x.id)),
                      child: ListTile(
                        contentPadding: const EdgeInsets.symmetric(horizontal: 20, vertical: 4),
                        leading: x.read
                            ? const CircleIcon(Icons.notifications_none_rounded, size: 42)
                            : CircleIcon(Icons.notifications_active_rounded, size: 42, color: x.priority == 'high' ? color : null, dark: x.priority != 'high'),
                        title: Text(x.title, style: TextStyle(fontWeight: x.read ? FontWeight.w400 : FontWeight.w700)),
                        subtitle: Text('${x.message}\n${ago(x.time)}'),
                        isThreeLine: true,
                        onTap: x.read ? null : () => act(() => repo.markRead(x.id)),
                      ),
                    );
                  },
                ),
        ),
      ),
    );
  }
}

class _SettingsSheet extends ConsumerStatefulWidget {
  const _SettingsSheet();

  @override
  ConsumerState<_SettingsSheet> createState() => _SettingsSheetState();
}

class _SettingsSheetState extends ConsumerState<_SettingsSheet> {
  Map<String, bool>? _s;

  static const _labels = {
    'push_enabled': ('Push notifications', 'Alerts on this phone'),
    'email_enabled': ('Email', 'Copies to your business email'),
    'invoice_notifications': ('Invoices', 'When KRA rejects an invoice'),
    'sync_notifications': ('Sync', 'Device and queue problems'),
    'compliance_notifications': ('Compliance', 'KRA reminders and reports'),
    'system_notifications': ('System', 'Service updates'),
  };

  Future<void> _toggle(String key, bool v) async {
    final next = {...?_s, key: v};
    setState(() => _s = next);
    final ok = await runAction(context, () => ref.read(repoProvider).saveNotificationSettings(next));
    if (!ok && mounted) setState(() => _s = {...next, key: !v});
  }

  @override
  Widget build(BuildContext context) {
    final value = ref.watch(_settingsProvider);
    _s ??= value.value;
    return SafeArea(
      child: Padding(
        padding: const EdgeInsets.only(bottom: 12),
        child: _s == null
            ? (value.hasError
                ? ErrorState(message: '${value.error}', onRetry: () => ref.invalidate(_settingsProvider))
                : const Padding(padding: EdgeInsets.all(40), child: Center(child: CircularProgressIndicator())))
            : Column(mainAxisSize: MainAxisSize.min, children: [
                const Padding(padding: EdgeInsets.symmetric(horizontal: 24), child: SheetTitle('Notification settings')),
                for (final e in _labels.entries)
                  SwitchListTile(
                    title: Text(e.value.$1),
                    subtitle: Text(e.value.$2),
                    value: _s![e.key] ?? true,
                    onChanged: (v) => _toggle(e.key, v),
                  ),
              ]),
      ),
    );
  }
}
