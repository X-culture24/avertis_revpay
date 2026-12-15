import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:path_provider/path_provider.dart';
import 'package:share_plus/share_plus.dart';

import '../core/api.dart';
import '../core/format.dart';
import '../core/theme.dart';
import '../models/models.dart';

void toast(BuildContext context, String message, {bool error = false}) {
  final m = ScaffoldMessenger.maybeOf(context);
  m?.hideCurrentSnackBar();
  m?.showSnackBar(SnackBar(content: Text(message), backgroundColor: error ? AppColors.error : null));
}

/// Runs [task], showing its error (or [done]) as a toast. Returns success.
Future<bool> runAction(BuildContext context, Future<Object?> Function() task, {String? done}) async {
  try {
    final r = await task();
    if (context.mounted) {
      final msg = done ?? (r is String && r.isNotEmpty ? r : null);
      if (msg != null) toast(context, msg);
    }
    return true;
  } catch (e) {
    if (context.mounted) toast(context, ApiException.from(e).message, error: true);
    return false;
  }
}

/// Asks before an action. [details] are shown as label/value rows so the
/// person sees exactly what will happen.
Future<bool> confirm(BuildContext context,
    {required String title,
    required String message,
    String action = 'Confirm',
    bool destructive = false,
    List<(String, String)> details = const []}) async {
  final ok = await showDialog<bool>(
    context: context,
    builder: (c) => AlertDialog(
      title: Text(title),
      content: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Text(message, style: const TextStyle(color: AppColors.muted, height: 1.4)),
        if (details.isNotEmpty) ...[
          const SizedBox(height: 14),
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 4),
            decoration: BoxDecoration(color: AppColors.surface, borderRadius: BorderRadius.circular(14)),
            child: Column(children: [for (final (k, v) in details) InfoRow(k, v)]),
          ),
        ],
      ]),
      actionsPadding: const EdgeInsets.fromLTRB(16, 0, 16, 16),
      actions: [
        Row(children: [
          Expanded(
            child: OutlinedButton(
              style: OutlinedButton.styleFrom(minimumSize: const Size.fromHeight(48)),
              onPressed: () => Navigator.pop(c, false),
              child: const Text('Cancel'),
            ),
          ),
          const SizedBox(width: 10),
          Expanded(
            child: FilledButton(
              style: FilledButton.styleFrom(
                minimumSize: const Size.fromHeight(48),
                backgroundColor: destructive ? AppColors.error : null,
              ),
              onPressed: () => Navigator.pop(c, true),
              child: FittedBox(fit: BoxFit.scaleDown, child: Text(action, maxLines: 1)),
            ),
          ),
        ]),
      ],
    ),
  );
  return ok == true;
}

/// Saves a downloaded file and opens the share sheet for it.
Future<void> shareFile(BuildContext context, ({List<int> bytes, String name}) file, {String? text}) async {
  final box = context.findRenderObject() as RenderBox?;
  final origin = box == null || !box.hasSize ? null : box.localToGlobal(Offset.zero) & box.size;
  final dir = await getTemporaryDirectory();
  final f = File('${dir.path}/${file.name}');
  await f.writeAsBytes(file.bytes, flush: true);
  await SharePlus.instance.share(ShareParams(
    files: [XFile(f.path)],
    text: text,
    sharePositionOrigin: origin,
  ));
}

class StatusChip extends StatelessWidget {
  const StatusChip(this.status, {super.key});
  final InvoiceStatus status;

  @override
  Widget build(BuildContext context) => Pill(status.label, AppColors.status(status));
}

/// A small coloured pill, e.g. a device status.
class Pill extends StatelessWidget {
  const Pill(this.text, this.color, {super.key});
  final String text;
  final Color color;

  @override
  Widget build(BuildContext context) => Container(
        padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 4),
        decoration: BoxDecoration(color: color.withValues(alpha: 0.10), borderRadius: BorderRadius.circular(20)),
        child: Row(mainAxisSize: MainAxisSize.min, children: [
          Container(width: 6, height: 6, decoration: BoxDecoration(color: color, shape: BoxShape.circle)),
          const SizedBox(width: 5),
          Text(text, style: TextStyle(color: color, fontSize: 11.5, fontWeight: FontWeight.w600)),
        ]),
      );
}

/// Loading, error (with retry) and data states of an async value.
class AsyncBody<T> extends StatelessWidget {
  const AsyncBody({super.key, required this.value, required this.data, required this.onRetry});
  final AsyncValue<T> value;
  final Widget Function(T data) data;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    return value.when(
      skipLoadingOnRefresh: true,
      skipLoadingOnReload: true,
      data: data,
      loading: () => const Center(child: CircularProgressIndicator(strokeWidth: 2.5)),
      error: (e, _) => ErrorState(message: ApiException.from(e).message, onRetry: onRetry),
    );
  }
}

class ErrorState extends StatelessWidget {
  const ErrorState({super.key, required this.message, required this.onRetry});
  final String message;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) => Center(
        child: Padding(
          padding: const EdgeInsets.all(32),
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            const CircleIcon(Icons.cloud_off_rounded, size: 72),
            const SizedBox(height: 12),
            Text(message, textAlign: TextAlign.center, style: const TextStyle(color: AppColors.muted)),
            const SizedBox(height: 16),
            OutlinedButton.icon(
              onPressed: onRetry,
              icon: const Icon(Icons.refresh),
              label: const Text('Try again'),
              style: OutlinedButton.styleFrom(minimumSize: const Size(160, 48)),
            ),
          ]),
        ),
      );
}

class EmptyState extends StatelessWidget {
  const EmptyState({super.key, required this.icon, required this.title, this.message, this.action});
  final IconData icon;
  final String title;
  final String? message;
  final Widget? action;

  @override
  Widget build(BuildContext context) => Center(
        child: Padding(
          padding: const EdgeInsets.all(32),
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            CircleIcon(icon, size: 76),
            const SizedBox(height: 12),
            const SizedBox(height: 4),
            Text(title, style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w700)),
            if (message != null) ...[
              const SizedBox(height: 6),
              Text(message!, textAlign: TextAlign.center, style: const TextStyle(color: AppColors.muted)),
            ],
            if (action != null) ...[const SizedBox(height: 16), action!],
          ]),
        ),
      );
}

class MenuAction {
  const MenuAction(this.label, this.icon, this.onTap, {this.destructive = false, this.enabled = true});
  final String label;
  final IconData icon;
  final VoidCallback onTap;
  final bool destructive;
  final bool enabled;
}

/// A ⋮ button listing a screen's actions.
class ActionsMenu extends StatelessWidget {
  const ActionsMenu({super.key, required this.actions, this.tooltip = 'More actions'});
  final List<MenuAction> actions;
  final String tooltip;

  @override
  Widget build(BuildContext context) => PopupMenuButton<int>(
        tooltip: tooltip,
        icon: const Icon(Icons.more_vert_rounded),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
        onSelected: (i) => actions[i].onTap(),
        itemBuilder: (_) => [
          for (var i = 0; i < actions.length; i++)
            PopupMenuItem(
              value: i,
              enabled: actions[i].enabled,
              child: Row(children: [
                Icon(actions[i].icon, size: 20, color: actions[i].destructive ? AppColors.error : null),
                const SizedBox(width: 12),
                Text(actions[i].label, style: TextStyle(color: actions[i].destructive ? AppColors.error : null)),
              ]),
            ),
        ],
      );
}

/// A titled block: bold heading above a soft grey card.
class SectionCard extends StatelessWidget {
  const SectionCard({super.key, this.title, this.trailing, required this.child, this.padding = const EdgeInsets.all(18)});
  final String? title;
  final Widget? trailing;
  final Widget child;
  final EdgeInsets padding;

  @override
  Widget build(BuildContext context) => Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        if (title != null)
          Padding(
            padding: const EdgeInsets.fromLTRB(4, 0, 0, 10),
            child: Row(children: [
              Expanded(child: Text(title!, style: const TextStyle(fontSize: 17, fontWeight: FontWeight.w700))),
              ?trailing,
            ]),
          ),
        Card(child: Padding(padding: padding, child: child)),
      ]);
}

/// A label and value on one line.
class InfoRow extends StatelessWidget {
  const InfoRow(this.label, this.value, {super.key, this.bold = false, this.selectable = false});
  final String label;
  final String value;
  final bool bold;
  final bool selectable;

  @override
  Widget build(BuildContext context) {
    final style = TextStyle(fontWeight: bold ? FontWeight.w700 : FontWeight.w500, fontSize: bold ? 17 : 14);
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 7),
      child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
        SizedBox(width: 120, child: Text(label, style: const TextStyle(color: AppColors.muted, fontSize: 14))),
        Expanded(
          child: selectable
              ? SelectableText(value, textAlign: TextAlign.right, style: style)
              : Text(value, textAlign: TextAlign.right, style: style),
        ),
      ]),
    );
  }
}

/// An icon in a round bubble.
class CircleIcon extends StatelessWidget {
  const CircleIcon(this.icon, {super.key, this.size = 44, this.dark = false, this.color});
  final IconData icon;
  final double size;
  final bool dark;
  final Color? color;

  @override
  Widget build(BuildContext context) => Container(
        width: size,
        height: size,
        decoration: BoxDecoration(shape: BoxShape.circle, color: dark ? AppColors.brand : (color?.withValues(alpha: 0.12) ?? AppColors.surface)),
        child: Icon(icon, size: size * 0.48, color: dark ? Colors.white : (color ?? AppColors.brand)),
      );
}

/// A round shortcut with a label under it (home screen quick actions).
class QuickAction extends StatelessWidget {
  const QuickAction({super.key, required this.icon, required this.label, required this.onTap, this.badge = 0});
  final IconData icon;
  final String label;
  final VoidCallback onTap;
  final int badge;

  @override
  Widget build(BuildContext context) => InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(16),
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: 6),
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            Badge(isLabelVisible: badge > 0, label: Text('$badge'), child: CircleIcon(icon, size: 56)),
            const SizedBox(height: 8),
            Text(label, textAlign: TextAlign.center, maxLines: 2, style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w500)),
          ]),
        ),
      );
}

/// Explains sandbox mode and the steps to KRA production approval.
Future<void> showSandboxInfo(BuildContext context) => showModalBottomSheet<void>(
      context: context,
      showDragHandle: true,
      isScrollControlled: true,
      useSafeArea: true,
      builder: (c) => SingleChildScrollView(
        padding: const EdgeInsets.fromLTRB(24, 0, 24, 24),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          const SheetTitle('You are in sandbox', subtitle: 'Everything works, but against KRA\'s test system.'),
          for (final (n, t, d) in const [
            ('1', 'Test here first', 'Issue invoices and credit notes. KRA\'s sandbox answers like the real system, but nothing counts for tax.'),
            ('2', 'Apply for production', 'Your business applies to KRA for eTIMS production approval of this system (OSCU or VSCU).'),
            ('3', 'Get your production device', 'KRA issues a device serial for production. Register it under More → KRA devices.'),
            ('4', 'Go live', 'Revpay switches your account to KRA production. From then on every invoice is a valid tax invoice.'),
          ])
            Padding(
              padding: const EdgeInsets.only(bottom: 14),
              child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
                CircleAvatar(radius: 14, backgroundColor: AppColors.ink, child: Text(n, style: const TextStyle(color: Colors.white, fontSize: 13, fontWeight: FontWeight.w700))),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                    Text(t, style: const TextStyle(fontWeight: FontWeight.w700, fontSize: 15)),
                    const SizedBox(height: 2),
                    Text(d, style: const TextStyle(color: AppColors.muted, height: 1.4)),
                  ]),
                ),
              ]),
            ),
          const SizedBox(height: 6),
          FilledButton(onPressed: () => Navigator.pop(c), child: const Text('Got it')),
        ]),
      ),
    );

/// A rounded icon with a label under it ("What would you like to do today?"
/// grid).
class TileAction extends StatelessWidget {
  const TileAction({super.key, required this.icon, required this.label, required this.onTap, this.badge = 0});
  final IconData icon;
  final String label;
  final VoidCallback onTap;
  final int badge;

  @override
  Widget build(BuildContext context) => InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(14),
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: 4),
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            Badge(
              isLabelVisible: badge > 0,
              label: Text('$badge'),
              child: Container(
                width: 48,
                height: 48,
                decoration: BoxDecoration(color: AppColors.surface, borderRadius: BorderRadius.circular(14)),
                child: Icon(icon, color: AppColors.ink, size: 24),
              ),
            ),
            const SizedBox(height: 8),
            Text(label,
                textAlign: TextAlign.center,
                maxLines: 2,
                style: const TextStyle(fontSize: 11.5, fontWeight: FontWeight.w500, height: 1.2)),
          ]),
        ),
      );
}

/// One row of a menu: round icon, title, optional subtitle, chevron.
class MenuRow extends StatelessWidget {
  const MenuRow({super.key, required this.icon, required this.title, this.subtitle, this.onTap, this.trailing, this.danger = false});
  final IconData icon;
  final String title;
  final String? subtitle;
  final VoidCallback? onTap;
  final Widget? trailing;
  final bool danger;

  @override
  Widget build(BuildContext context) => ListTile(
        onTap: onTap,
        contentPadding: const EdgeInsets.symmetric(horizontal: 14, vertical: 2),
        leading: CircleIcon(icon, size: 40, color: danger ? AppColors.error : null),
        title: Text(title, style: TextStyle(color: danger ? AppColors.error : AppColors.ink)),
        subtitle: subtitle == null ? null : Text(subtitle!, maxLines: 2, overflow: TextOverflow.ellipsis),
        trailing: trailing ?? (onTap == null || danger ? null : const Icon(Icons.chevron_right_rounded, color: AppColors.faint)),
      );
}

/// Rows in one rounded grey block, with an optional heading.
class MenuGroup extends StatelessWidget {
  const MenuGroup({super.key, this.title, required this.children});
  final String? title;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.only(bottom: 22),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          if (title != null)
            Padding(
              padding: const EdgeInsets.fromLTRB(4, 0, 0, 10),
              child: Text(title!, style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w700)),
            ),
          Card(
            clipBehavior: Clip.antiAlias,
            child: Padding(padding: const EdgeInsets.symmetric(vertical: 6), child: Column(children: children)),
          ),
        ]),
      );
}

/// "Today", "Yesterday" or the date, for statement-style lists.
String dayLabel(DateTime? d) {
  if (d == null) return 'Undated';
  final now = DateTime.now();
  final day = DateTime(d.year, d.month, d.day), today = DateTime(now.year, now.month, now.day);
  final diff = today.difference(day).inDays;
  if (diff == 0) return 'Today';
  if (diff == 1) return 'Yesterday';
  return dateOnly(d);
}

class DayHeader extends StatelessWidget {
  const DayHeader(this.label, {super.key});
  final String label;

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.fromLTRB(20, 18, 20, 6),
        child: Text(label.toUpperCase(),
            style: const TextStyle(color: AppColors.muted, fontSize: 12, fontWeight: FontWeight.w600, letterSpacing: 0.8)),
      );
}

/// A bottom sheet's title row.
class SheetTitle extends StatelessWidget {
  const SheetTitle(this.text, {super.key, this.subtitle});
  final String text;
  final String? subtitle;

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.only(bottom: 18),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Text(text, style: const TextStyle(fontSize: 22, fontWeight: FontWeight.w700)),
          if (subtitle != null) ...[
            const SizedBox(height: 4),
            Text(subtitle!, style: const TextStyle(color: AppColors.muted)),
          ],
        ]),
      );
}
