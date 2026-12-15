import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api.dart';
import '../../core/format.dart';
import '../../core/providers.dart';
import '../../core/theme.dart';
import '../../models/models.dart';
import '../../widgets/common.dart';

final apiKeysProvider = FutureProvider.autoDispose<List<Json>>((ref) => ref.watch(repoProvider).apiKeys());
final webhookProvider = FutureProvider.autoDispose<Json>((ref) => ref.watch(repoProvider).webhook());

/// Settings → Developer API: keys for other systems (POS, ERP, online
/// shop), the webhook that receives KRA results, and where the docs are.
class DeveloperScreen extends ConsumerWidget {
  const DeveloperScreen({super.key});

  String _root(WidgetRef ref) => ref.read(apiProvider).baseUrl.replaceFirst(RegExp(r'/api/mobile$'), '');

  Future<void> _newKey(BuildContext context, WidgetRef ref) async {
    final name = await _ask(context, title: 'New API key', label: 'Which system will use it?', hint: 'e.g. Shop till, Odoo, Website');
    if (name == null || !context.mounted) return;
    if (!await confirm(context,
        title: 'Create this key?',
        message: 'Anyone with the key can issue invoices for your business. Keep it on your server, never in an app or web page.',
        action: 'Create',
        details: [('Name', name)])) {
      return;
    }
    try {
      final key = await ref.read(repoProvider).createApiKey(name);
      ref.invalidate(apiKeysProvider);
      if (context.mounted) await _showOnce(context, 'Your API key', key, 'Copy it now. For your security it will not be shown again.');
    } catch (e) {
      if (context.mounted) toast(context, ApiException.from(e).message, error: true);
    }
  }

  Future<void> _revoke(BuildContext context, WidgetRef ref, Json k) async {
    if (!await confirm(context,
        title: 'Revoke this key?',
        message: 'Systems using it stop working at once. This cannot be undone.',
        action: 'Revoke',
        destructive: true,
        details: [('Name', '${k['name']}'), ('Key', '${k['prefix']}…')])) {
      return;
    }
    if (!context.mounted) return;
    await runAction(context, () async {
      await ref.read(repoProvider).revokeApiKey('${k['id']}');
      ref.invalidate(apiKeysProvider);
      return 'Key revoked';
    });
  }

  Future<void> _editWebhook(BuildContext context, WidgetRef ref, Json wh) async {
    final url = await _ask(context,
        title: 'Webhook URL',
        label: 'Your server address',
        hint: 'https://example.co.ke/revpay/webhook',
        initial: '${wh['url'] ?? ''}',
        keyboard: TextInputType.url);
    if (url == null || !context.mounted) return;
    if (!await confirm(context,
        title: 'Save webhook?',
        message: 'Revpay will send KRA results for every invoice to this address.',
        action: 'Save',
        details: [('URL', url)])) {
      return;
    }
    try {
      final saved = await ref.read(repoProvider).saveWebhook(url);
      ref.invalidate(webhookProvider);
      final secret = '${saved['secret'] ?? ''}';
      if (secret.isNotEmpty && context.mounted) {
        await _showOnce(context, 'Signing secret', secret, 'Use it to check the Revpay-Signature header. It will not be shown again.');
      } else if (context.mounted) {
        toast(context, 'Webhook saved');
      }
    } catch (e) {
      if (context.mounted) toast(context, ApiException.from(e).message, error: true);
    }
  }

  Future<void> _rotate(BuildContext context, WidgetRef ref, Json wh) async {
    if (!await confirm(context,
        title: 'New signing secret?',
        message: 'The old secret stops working at once. Update your server with the new one.',
        action: 'Replace',
        destructive: true)) {
      return;
    }
    try {
      final saved = await ref.read(repoProvider).saveWebhook('${wh['url']}', enabled: wh['enabled'] != false, rotateSecret: true);
      ref.invalidate(webhookProvider);
      if (context.mounted) await _showOnce(context, 'New signing secret', '${saved['secret']}', 'It will not be shown again.');
    } catch (e) {
      if (context.mounted) toast(context, ApiException.from(e).message, error: true);
    }
  }

  Future<void> _removeWebhook(BuildContext context, WidgetRef ref) async {
    if (!await confirm(context, title: 'Remove webhook?', message: 'Revpay stops sending KRA results to your server.', action: 'Remove', destructive: true)) {
      return;
    }
    if (!context.mounted) return;
    await runAction(context, () async {
      await ref.read(repoProvider).deleteWebhook();
      ref.invalidate(webhookProvider);
      return 'Webhook removed';
    });
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final keys = ref.watch(apiKeysProvider);
    final wh = ref.watch(webhookProvider);
    final root = _root(ref);
    return Scaffold(
      appBar: AppBar(title: const Text('Developer API')),
      body: RefreshIndicator(
        color: AppColors.ink,
        onRefresh: () async {
          ref.invalidate(apiKeysProvider);
          ref.invalidate(webhookProvider);
        },
        child: ListView(padding: const EdgeInsets.fromLTRB(20, 8, 20, 32), children: [
          Text.rich(
            const TextSpan(children: [
              TextSpan(text: 'Connect ', style: TextStyle(fontWeight: FontWeight.w300)),
              TextSpan(text: 'your own systems', style: TextStyle(fontWeight: FontWeight.w700)),
            ]),
            style: const TextStyle(fontFamily: font, fontSize: 30, height: 1.15, color: AppColors.ink),
          ),
          const SizedBox(height: 8),
          const Text(
            'Your till, ERP or online shop can issue KRA invoices through Revpay. Each invoice carries your own reference, so a resend never reports a sale twice.',
            style: TextStyle(color: AppColors.muted, fontSize: 15, height: 1.4),
          ),
          const SizedBox(height: 20),
          SectionCard(
            title: 'API keys',
            trailing: TextButton.icon(onPressed: () => _newKey(context, ref), icon: const Icon(Icons.add_rounded), label: const Text('New key')),
            child: AsyncBody(
              value: keys,
              onRetry: () => ref.invalidate(apiKeysProvider),
              data: (list) => list.isEmpty
                  ? const Padding(
                      padding: EdgeInsets.symmetric(vertical: 8),
                      child: Text('No keys yet. Create one for each system you connect.', style: TextStyle(color: AppColors.muted)),
                    )
                  : Column(children: [
                      for (final k in list)
                        ListTile(
                          contentPadding: EdgeInsets.zero,
                          leading: CircleIcon(Icons.key_rounded, size: 40, dark: k['revoked_at'] == null),
                          title: Text('${k['name']}', style: const TextStyle(fontWeight: FontWeight.w600)),
                          subtitle: Text(
                            k['revoked_at'] != null
                                ? '${k['prefix']}… · revoked'
                                : '${k['prefix']}… · ${k['last_used_at'] == null ? 'never used' : 'used ${dateTime(parseDate(k['last_used_at']))}'}',
                            style: const TextStyle(fontSize: 12.5),
                          ),
                          trailing: k['revoked_at'] != null
                              ? null
                              : IconButton(
                                  tooltip: 'Revoke',
                                  icon: const Icon(Icons.block_rounded, color: AppColors.error),
                                  onPressed: () => _revoke(context, ref, k)),
                        ),
                    ]),
            ),
          ),
          const SizedBox(height: 20),
          SectionCard(
            title: 'Webhook',
            child: AsyncBody(
              value: wh,
              onRetry: () => ref.invalidate(webhookProvider),
              data: (w) => w['configured'] != true
                  ? Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                      const Text('Get KRA\'s answer (receipt number, signature, QR code) sent to your server as soon as it arrives.',
                          style: TextStyle(color: AppColors.muted, height: 1.4)),
                      const SizedBox(height: 12),
                      FilledButton(onPressed: () => _editWebhook(context, ref, w), child: const Text('Set webhook URL')),
                    ])
                  : Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                      InfoRow('URL', '${w['url']}', selectable: true),
                      InfoRow('Signing secret', '${w['secret_hint']}'),
                      const SizedBox(height: 10),
                      Row(children: [
                        Expanded(child: OutlinedButton(onPressed: () => _editWebhook(context, ref, w), child: const Text('Change URL'))),
                        const SizedBox(width: 10),
                        Expanded(
                          child: OutlinedButton(
                              onPressed: () => runAction(context, () async {
                                    final m = await ref.read(repoProvider).testWebhook();
                                    Future.delayed(const Duration(seconds: 6), () => ref.invalidate(webhookProvider));
                                    return m;
                                  }),
                              child: const Text('Send test')),
                        ),
                      ]),
                      const SizedBox(height: 10),
                      Row(children: [
                        Expanded(child: OutlinedButton(onPressed: () => _rotate(context, ref, w), child: const Text('New secret'))),
                        const SizedBox(width: 10),
                        Expanded(
                          child: TextButton(
                              onPressed: () => _removeWebhook(context, ref),
                              child: const Text('Remove', style: TextStyle(color: AppColors.error))),
                        ),
                      ]),
                      if (((w['deliveries'] as List?) ?? const []).isNotEmpty) ...[
                        const Divider(height: 28),
                        const Text('Recent deliveries', style: TextStyle(fontWeight: FontWeight.w700)),
                        const SizedBox(height: 4),
                        for (final d in (w['deliveries'] as List).cast<Map>().take(10)) _Delivery(d.cast<String, dynamic>()),
                      ],
                    ]),
            ),
          ),
          const SizedBox(height: 20),
          SectionCard(
            title: 'For your developer',
            child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
              InfoRow('API address', '$root/api/v1', selectable: true),
              InfoRow('Specification', '$root/api/v1/openapi.yaml', selectable: true),
              const SizedBox(height: 8),
              const Text(
                'Send the key as "Authorization: Bearer rvp_…". POST /invoices issues one invoice; POST /invoices/batch takes up to 500. Always send external_ref.',
                style: TextStyle(color: AppColors.muted, fontSize: 13, height: 1.4),
              ),
              const SizedBox(height: 10),
              OutlinedButton.icon(
                onPressed: () {
                  Clipboard.setData(ClipboardData(text: '$root/api/v1/openapi.yaml'));
                  toast(context, 'Specification link copied');
                },
                icon: const Icon(Icons.copy_rounded, size: 18),
                label: const Text('Copy specification link'),
              ),
            ]),
          ),
        ]),
      ),
    );
  }
}

class _Delivery extends StatelessWidget {
  const _Delivery(this.d);
  final Json d;

  @override
  Widget build(BuildContext context) {
    final status = '${d['status']}';
    final (icon, color) = switch (status) {
      'delivered' => (Icons.check_circle_rounded, AppColors.success),
      'failed' => (Icons.error_rounded, AppColors.error),
      _ => (Icons.schedule_rounded, AppColors.warning),
    };
    final err = '${d['last_error'] ?? ''}';
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 5),
      child: Row(children: [
        Icon(icon, color: color, size: 18),
        const SizedBox(width: 10),
        Expanded(
          child: Text('${d['event']} · ${dateTime(parseDate(d['created_at']))}${err.isEmpty ? '' : '\n$err'}',
              style: const TextStyle(fontSize: 12.5)),
        ),
        Text(status == 'delivered' ? 'Delivered' : status == 'failed' ? 'Failed' : 'Retrying',
            style: TextStyle(color: color, fontSize: 12.5, fontWeight: FontWeight.w600)),
      ]),
    );
  }
}

/// Asks for one line of text; null when cancelled.
Future<String?> _ask(BuildContext context,
    {required String title, required String label, String? hint, String initial = '', TextInputType? keyboard}) async {
  final r = await showModalBottomSheet<String>(
    context: context,
    isScrollControlled: true,
    showDragHandle: true,
    useSafeArea: true,
    builder: (_) => _AskSheet(title: title, label: label, hint: hint, initial: initial, keyboard: keyboard),
  );
  return r == null || r.isEmpty ? null : r;
}

/// Owns its text controller, so it is disposed only after the closing animation.
class _AskSheet extends StatefulWidget {
  const _AskSheet({required this.title, required this.label, this.hint, required this.initial, this.keyboard});
  final String title, label, initial;
  final String? hint;
  final TextInputType? keyboard;

  @override
  State<_AskSheet> createState() => _AskSheetState();
}

class _AskSheetState extends State<_AskSheet> {
  late final _c = TextEditingController(text: widget.initial);

  @override
  void dispose() {
    _c.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Padding(
        padding: EdgeInsets.fromLTRB(24, 0, 24, 24 + MediaQuery.of(context).viewInsets.bottom),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          SheetTitle(widget.title),
          TextField(
            controller: _c,
            autofocus: true,
            keyboardType: widget.keyboard,
            decoration: InputDecoration(labelText: widget.label, hintText: widget.hint),
            onSubmitted: (v) => Navigator.pop(context, v.trim()),
          ),
          const SizedBox(height: 16),
          FilledButton(onPressed: () => Navigator.pop(context, _c.text.trim()), child: const Text('Continue')),
        ]),
      );
}

/// Shows a secret once, with a copy button.
Future<void> _showOnce(BuildContext context, String title, String value, String note) => showModalBottomSheet<void>(
      context: context,
      isDismissible: false,
      enableDrag: false,
      showDragHandle: true,
      useSafeArea: true,
      builder: (ctx) => Padding(
        padding: const EdgeInsets.fromLTRB(24, 0, 24, 24),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          SheetTitle(title, subtitle: note),
          Container(
            padding: const EdgeInsets.all(14),
            decoration: BoxDecoration(color: AppColors.surface, borderRadius: BorderRadius.circular(14)),
            child: SelectableText(value, style: const TextStyle(fontFamily: 'monospace', fontSize: 14)),
          ),
          const SizedBox(height: 14),
          OutlinedButton.icon(
            onPressed: () {
              Clipboard.setData(ClipboardData(text: value));
              toast(ctx, 'Copied');
            },
            icon: const Icon(Icons.copy_rounded, size: 18),
            label: const Text('Copy'),
          ),
          const SizedBox(height: 8),
          FilledButton(onPressed: () => Navigator.pop(ctx), child: const Text('I have saved it')),
        ]),
      ),
    );
