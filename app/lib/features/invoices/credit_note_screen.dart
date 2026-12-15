import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api.dart';
import '../../core/format.dart';
import '../../core/providers.dart';
import '../../core/theme.dart';
import '../../models/models.dart';
import '../../widgets/common.dart';
import '../../widgets/result_screen.dart';
import 'create_invoice_screen.dart' show Line;

/// Issues a credit note against an approved sale: choose what to reverse
/// (all of it, or fewer of each item) and KRA's reason.
class CreditNoteScreen extends ConsumerWidget {
  const CreditNoteScreen({super.key, required this.saleId});
  final String saleId;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final value = ref.watch(invoiceProvider(saleId));
    final sale = value.value;
    if (sale != null) return _CreditForm(sale: sale);
    return Scaffold(
      appBar: AppBar(title: const Text('Credit note')),
      body: AsyncBody(value: value, onRetry: () => ref.invalidate(invoiceProvider(saleId)), data: (_) => const SizedBox()),
    );
  }
}

class _CreditForm extends ConsumerStatefulWidget {
  const _CreditForm({required this.sale});
  final Invoice sale;

  @override
  ConsumerState<_CreditForm> createState() => _CreditFormState();
}

class _CreditFormState extends ConsumerState<_CreditForm> {
  late final List<InvoiceItem> _items = widget.sale.items;
  late final List<double> _qty = [for (final it in _items) it.quantity];
  String? _reason;
  bool _busy = false;
  bool _done = false;

  List<Line> get _lines => [
        for (var i = 0; i < _items.length; i++)
          if (_qty[i] > 0)
            Line(
              name: _items[i].name,
              code: _items[i].code,
              quantity: _qty[i],
              price: _items[i].unitPrice,
              taxType: _items[i].taxType.isEmpty ? 'A' : _items[i].taxType,
              unit: _items[i].unit.isEmpty ? 'PCS' : _items[i].unit,
            ),
      ];
  int get _total => _lines.fold(0, (s, l) => s + l.totalCents);
  bool get _changed => _reason != null || [for (var i = 0; i < _items.length; i++) _qty[i] != _items[i].quantity].any((x) => x);

  void _step(int i, double by) => setState(() => _qty[i] = (_qty[i] + by).clamp(0, _items[i].quantity).toDouble());

  Future<void> _submit() async {
    final sale = widget.sale;
    if (_lines.isEmpty) {
      toast(context, 'Choose at least one item to credit', error: true);
      return;
    }
    if (_reason == null) {
      toast(context, 'Choose why you are issuing the credit note', error: true);
      return;
    }
    final sandbox = ref.read(sessionProvider).value?.company?.sandbox ?? true;
    if (!await confirm(context,
        title: 'Issue this credit note?',
        message: 'It will be sent to KRA and reduces your sales and VAT. It cannot be undone.'
            '${sandbox ? '\n\nSandbox: this is a test sent to KRA\'s sandbox.' : ''}',
        action: 'Issue',
        details: [
          ('Reverses', '${sale.kind} ${sale.shortNumber}'),
          ('Customer', sale.customerLabel),
          ('Reason', refundReasons[_reason] ?? _reason!),
          ('Credit', money(_total / 100, currency: sale.currency)),
        ])) {
      return;
    }
    if (!mounted) return;
    setState(() => _busy = true);
    try {
      final r = await ref.read(repoProvider).createInvoice({
        'transaction_type': 'refund',
        'original_invoice_id': sale.id,
        'refund_reason': _reason,
        'items': [for (final l in _lines) l.toJson()],
      });
      ref.invalidate(dashboardProvider);
      ref.invalidate(recentInvoicesProvider);
      ref.invalidate(invoiceProvider(sale.id));
      if (!mounted) return;
      final cn = r.invoice;
      final (kind, title, message) = switch (cn.status) {
        InvoiceStatus.confirmed => (ResultKind.success, 'Credit note approved', 'KRA approved the credit note. It is deducted from your sales and VAT.'),
        InvoiceStatus.failed => (ResultKind.failed, 'KRA did not accept it', cn.error.isEmpty ? 'Open it to see why, then resend.' : cn.error),
        _ => (ResultKind.pending, 'Credit note saved', 'It will be sent to KRA automatically.'),
      };
      _done = true;
      showResult(
        context,
        ResultArgs(
          kind: kind,
          title: title,
          message: '$message${sandbox ? '\n\nSandbox: not a valid tax document until your business is approved for KRA production.' : ''}',
          details: [
            ('Reverses', '${sale.kind} ${sale.shortNumber}'),
            ('Credit', money(cn.total, currency: cn.currency)),
            if (cn.receiptNo.isNotEmpty) ('KRA receipt', cn.receiptNo),
            ('Reason', refundReasons[cn.refundReason] ?? cn.refundReason),
          ],
          primaryLabel: 'View credit note',
          primaryLocation: '/invoices/${cn.id}',
        ),
        replace: true,
      );
    } catch (e) {
      if (mounted) toast(context, ApiException.from(e).message, error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final sale = widget.sale;
    return PopScope(
      canPop: _done || (!_changed && !_busy),
      onPopInvokedWithResult: (didPop, _) async {
        if (didPop || _busy) return;
        final nav = Navigator.of(context);
        if (await confirm(context, title: 'Discard credit note?', message: 'Nothing has been sent to KRA.', action: 'Discard', destructive: true)) {
          _done = true;
          if (nav.mounted) nav.pop();
        }
      },
      child: Scaffold(
        appBar: AppBar(title: const Text('Credit note')),
        body: ListView(padding: const EdgeInsets.fromLTRB(20, 8, 20, 24), children: [
          Text.rich(
            TextSpan(children: [
              const TextSpan(text: 'Reverse ', style: TextStyle(fontWeight: FontWeight.w300)),
              TextSpan(text: '${sale.kind.toLowerCase()} ${sale.shortNumber}', style: const TextStyle(fontWeight: FontWeight.w700)),
            ]),
            style: const TextStyle(fontFamily: font, fontSize: 30, height: 1.15, color: AppColors.ink),
          ),
          const SizedBox(height: 6),
          Text('${sale.customerLabel} · ${money(sale.total, currency: sale.currency)} · ${dateOnly(sale.transactionDate ?? sale.createdAt)}',
              style: const TextStyle(color: AppColors.muted, fontSize: 15)),
          const SizedBox(height: 22),
          SectionCard(
            title: 'What is being reversed?',
            padding: const EdgeInsets.fromLTRB(16, 8, 8, 8),
            child: Column(children: [
              for (var i = 0; i < _items.length; i++)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 6),
                  child: Row(children: [
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                        Text(_items[i].name, style: const TextStyle(fontWeight: FontWeight.w600, fontSize: 15)),
                        Text('of ${qty(_items[i].quantity)} ${_items[i].unit} × ${amount(_items[i].unitPrice)}',
                            style: const TextStyle(color: AppColors.muted, fontSize: 12.5)),
                      ]),
                    ),
                    IconButton(
                      tooltip: 'Fewer',
                      onPressed: _qty[i] > 0 ? () => _step(i, -1) : null,
                      icon: const Icon(Icons.remove_circle_outline_rounded),
                    ),
                    SizedBox(
                      width: 40,
                      child: Text(qty(_qty[i]), textAlign: TextAlign.center, style: const TextStyle(fontSize: 17, fontWeight: FontWeight.w700)),
                    ),
                    IconButton(
                      tooltip: 'More',
                      onPressed: _qty[i] < _items[i].quantity ? () => _step(i, 1) : null,
                      icon: const Icon(Icons.add_circle_outline_rounded),
                    ),
                  ]),
                ),
            ]),
          ),
          const SizedBox(height: 22),
          SectionCard(
            title: 'Why? (KRA reason)',
            child: Wrap(spacing: 8, runSpacing: 8, children: [
              for (final e in refundReasons.entries)
                ChoiceChip(
                  label: Text(e.value),
                  selected: _reason == e.key,
                  showCheckmark: false,
                  labelStyle: TextStyle(color: _reason == e.key ? Colors.white : AppColors.ink),
                  onSelected: (_) => setState(() => _reason = e.key),
                ),
            ]),
          ),
          const SizedBox(height: 22),
          SectionCard(child: InfoRow('Credit total', money(_total / 100, currency: sale.currency), bold: true)),
        ]),
        bottomNavigationBar: SafeArea(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(20, 8, 20, 10),
            child: FilledButton(
              onPressed: _busy ? null : _submit,
              child: _busy
                  ? const SizedBox(width: 22, height: 22, child: CircularProgressIndicator(strokeWidth: 2.5, color: Colors.white))
                  : Text('Issue credit note · ${money(_total / 100, currency: sale.currency)}'),
            ),
          ),
        ),
      ),
    );
  }
}
