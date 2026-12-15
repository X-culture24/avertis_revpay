import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/format.dart';
import '../../core/providers.dart';
import '../../core/theme.dart';
import '../../models/models.dart';
import '../../widgets/common.dart';

class InvoiceScreen extends ConsumerWidget {
  const InvoiceScreen({super.key, required this.id});
  final String id;

  Future<void> _resync(BuildContext context, WidgetRef ref) async {
    if (!await confirm(context,
        title: 'Resend to KRA?',
        message: 'This invoice will be sent to KRA again. You will be notified when KRA answers.',
        action: 'Resend')) {
      return;
    }
    if (!context.mounted) return;
    if (await runAction(context, () => ref.read(repoProvider).resync(id))) {
      ref.invalidate(invoiceProvider(id));
      ref.invalidate(dashboardProvider);
    }
  }

  Future<void> _pdf(BuildContext context, WidgetRef ref, Invoice inv) => runAction(context, () async {
        final file = await ref.read(repoProvider).invoicePdf(inv);
        if (context.mounted) await shareFile(context, file, text: 'Invoice ${inv.number}');
        return null;
      });

  /// What is happening with KRA, and what the person can do about it.
  List<Widget> _statusNotes(BuildContext context, WidgetRef ref, Invoice inv) {
    final sandbox = ref.watch(sessionProvider).value?.company?.sandbox ?? false;
    final (IconData icon, Color color, String title, String text)? note = switch (inv.status) {
      InvoiceStatus.failed => (
          Icons.error_outline_rounded,
          AppColors.error,
          'KRA did not accept this ${inv.kind.toLowerCase()}',
          '${inv.error.isEmpty ? 'No reason was given.' : inv.error}\nCorrect the problem (device, customer PIN or items), then tap Resend.'
        ),
      InvoiceStatus.retry => (
          Icons.sync_rounded,
          AppColors.warning,
          'Resending automatically · attempt ${inv.retryCount}',
          'KRA did not answer${inv.error.isEmpty ? '' : ' (${inv.error})'}. Revpay keeps trying in the background, waiting longer each time. You can also tap Resend now.'
        ),
      InvoiceStatus.pending || InvoiceStatus.sent => (
          Icons.schedule_rounded,
          AppColors.muted,
          'Waiting for KRA',
          inv.mode.toLowerCase() == 'vscu'
              ? 'Virtual (VSCU) invoices are sent to KRA in batches.'
              : 'KRA has not answered yet. Pull down to refresh.'
        ),
      _ => null,
    };
    return [
      if (note != null) ...[
        const SizedBox(height: 18),
        _Note(icon: note.$1, color: note.$2, title: note.$3, text: note.$4),
      ],
      if (sandbox) ...[
        const SizedBox(height: 12),
        const _Note(
          icon: Icons.science_outlined,
          color: AppColors.ink,
          title: 'Sandbox',
          text: 'Sent to KRA\'s test system. Not a valid tax document until your business is approved for KRA production.',
        ),
      ],
    ];
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final value = ref.watch(invoiceProvider(id));
    final inv = value.value;
    return Scaffold(
      appBar: AppBar(
        title: Text(inv == null ? 'Invoice' : '${inv.kind} ${inv.shortNumber}'),
        actions: [
          if (inv != null)
            ActionsMenu(actions: [
              MenuAction('View receipt', Icons.receipt_outlined, () => context.push('/invoices/$id/receipt'),
                  enabled: inv.status == InvoiceStatus.confirmed),
              MenuAction('Share PDF', Icons.picture_as_pdf_outlined, () => _pdf(context, ref, inv),
                  enabled: inv.status == InvoiceStatus.confirmed),
              MenuAction('Send to KRA again', Icons.sync, () => _resync(context, ref), enabled: inv.canResync),
              if (inv.canCredit) MenuAction('Issue credit note', Icons.undo_rounded, () => context.push('/invoices/$id/credit')),
              MenuAction('Copy invoice number', Icons.copy, () {
                Clipboard.setData(ClipboardData(text: inv.number));
                toast(context, 'Invoice number copied');
              }),
            ]),
        ],
      ),
      body: AsyncBody(
        value: value,
        onRetry: () => ref.invalidate(invoiceProvider(id)),
        data: (inv) => RefreshIndicator(
          color: AppColors.ink,
          onRefresh: () => ref.refresh(invoiceProvider(id).future),
          child: ListView(padding: const EdgeInsets.fromLTRB(20, 8, 20, 32), children: [
            _Header(inv: inv),
            const SizedBox(height: 24),
            Row(children: [
              Expanded(
                child: QuickAction(
                  icon: Icons.receipt_rounded,
                  label: 'Receipt',
                  onTap: inv.status == InvoiceStatus.confirmed
                      ? () => context.push('/invoices/$id/receipt')
                      : () => toast(context, 'The receipt is ready once KRA approves the invoice.'),
                ),
              ),
              // KRA's TIS rules: no receipt of any kind before KRA has answered.
              Expanded(
                child: QuickAction(
                  icon: Icons.ios_share_rounded,
                  label: 'Share PDF',
                  onTap: inv.status == InvoiceStatus.confirmed
                      ? () => _pdf(context, ref, inv)
                      : () => toast(context, 'The PDF is ready once KRA approves the invoice.'),
                ),
              ),
              Expanded(
                child: inv.canResync
                    ? QuickAction(icon: Icons.sync_rounded, label: 'Resend', onTap: () => _resync(context, ref))
                    : inv.canCredit
                    ? QuickAction(icon: Icons.undo_rounded, label: 'Credit note', onTap: () => context.push('/invoices/$id/credit'))
                    : QuickAction(
                        icon: Icons.copy_rounded,
                        label: 'Copy no.',
                        onTap: () {
                          Clipboard.setData(ClipboardData(text: inv.number));
                          toast(context, 'Invoice number copied');
                        },
                      ),
              ),
            ]),
            ..._statusNotes(context, ref, inv),
            const SizedBox(height: 24),
            SectionCard(
              title: 'Details',
              child: Column(children: [
                InfoRow(inv.isCreditNote ? 'Credit note no.' : inv.isReverse ? 'Reverse invoice no.' : 'Invoice no.', inv.number, selectable: true),
                if (inv.isCreditNote && inv.originalNumber.isNotEmpty) InfoRow('Reverses', inv.originalNumber, selectable: true),
                if (inv.isCreditNote && inv.refundReason.isNotEmpty) InfoRow('Reason', refundReasonLabel(inv.refundReason)),
                if (inv.isReverse)
                  InfoRow('KRA', inv.status == InvoiceStatus.confirmed ? 'Recorded as your purchase' : 'Not yet recorded')
                else
                  InfoRow('CU invoice no.', inv.cuInvoiceNo.isEmpty ? 'Not yet issued' : inv.cuInvoiceNo, selectable: true),
                InfoRow('Date', dateTime(inv.transactionDate ?? inv.createdAt)),
                InfoRow(inv.isReverse ? 'Seller' : 'Customer', inv.customerLabel),
                if (inv.customerTin.isNotEmpty) InfoRow(inv.isReverse ? 'Seller PIN' : 'Customer PIN', inv.customerTin),
                if (inv.supplierInvoiceNo.isNotEmpty) InfoRow('Seller\'s invoice', inv.supplierInvoiceNo),
                InfoRow('Paid by', paymentLabel(inv.paymentType)),
                if (inv.mode.isNotEmpty) InfoRow('Device mode', inv.mode.toUpperCase()),
                if (inv.syncedAt != null) InfoRow('Sent to KRA', dateTime(inv.syncedAt)),
              ]),
            ),
            const SizedBox(height: 22),
            SectionCard(
              title: 'Items',
              child: Column(children: [
                for (final it in inv.items)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 7),
                    child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
                      Expanded(
                        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                          Text(it.name, style: const TextStyle(fontWeight: FontWeight.w600)),
                          const SizedBox(height: 2),
                          Text('${qty(it.quantity)} ${it.unit} × ${amount(it.unitPrice)} · VAT ${it.taxType} (${qty(it.taxRate)}%)',
                              style: const TextStyle(color: AppColors.muted, fontSize: 12.5)),
                        ]),
                      ),
                      Text(amount(it.lineTotal), style: const TextStyle(fontWeight: FontWeight.w600)),
                    ]),
                  ),
                const Padding(padding: EdgeInsets.symmetric(vertical: 8), child: Divider()),
                InfoRow('Subtotal', money(inv.total - inv.tax, currency: inv.currency)),
                InfoRow('VAT', money(inv.tax, currency: inv.currency)),
                InfoRow(inv.isCreditNote ? 'Credit total' : 'Total', money(inv.isCreditNote ? -inv.total : inv.total, currency: inv.currency), bold: true),
              ]),
            ),
            if (inv.isCreditNote && inv.originalInvoiceId.isNotEmpty) ...[
              const SizedBox(height: 14),
              OutlinedButton.icon(
                onPressed: () => context.push('/invoices/${inv.originalInvoiceId}'),
                icon: const Icon(Icons.open_in_new_rounded, size: 18),
                label: const Text('Open the original invoice'),
              ),
            ],

          ]),
        ),
      ),
    );
  }
}

class _Header extends StatelessWidget {
  const _Header({required this.inv});
  final Invoice inv;

  @override
  Widget build(BuildContext context) {
    final color = AppColors.status(inv.status);
    final (icon, text) = switch (inv.status) {
      InvoiceStatus.confirmed => (Icons.check_rounded, 'Approved by KRA'),
      InvoiceStatus.failed => (Icons.close_rounded, 'Rejected by KRA'),
      InvoiceStatus.retry => (Icons.sync_rounded, 'Resending to KRA · attempt ${inv.retryCount}'),
      _ => (Icons.schedule_rounded, 'Waiting for KRA'),
    };
    return Column(children: [
      const SizedBox(height: 8),
      inv.status == InvoiceStatus.confirmed
          ? Container(
              width: 72,
              height: 72,
              decoration: BoxDecoration(color: AppColors.ink, borderRadius: BorderRadius.circular(22)),
              child: Icon(icon, color: Colors.white, size: 42),
            )
          : CircleIcon(icon, size: 68, color: color),
      const SizedBox(height: 14),
      Text(text, style: TextStyle(color: inv.status == InvoiceStatus.confirmed ? AppColors.ink : color, fontWeight: FontWeight.w600)),
      const SizedBox(height: 6),
      FittedBox(
        fit: BoxFit.scaleDown,
        child: Text(money(inv.isCreditNote ? -inv.total : inv.total, currency: inv.currency),
            style: const TextStyle(fontSize: 34, fontWeight: FontWeight.w700, letterSpacing: -0.5)),
      ),
      const SizedBox(height: 4),
      Text('${inv.customerLabel} · ${dateTime(inv.createdAt)}', style: const TextStyle(color: AppColors.muted, fontSize: 13)),
    ]);
  }
}

class _Note extends StatelessWidget {
  const _Note({required this.icon, required this.color, required this.title, required this.text});
  final IconData icon;
  final Color color;
  final String title, text;

  @override
  Widget build(BuildContext context) => Container(
        padding: const EdgeInsets.all(14),
        decoration: BoxDecoration(
          color: color.withValues(alpha: 0.07),
          borderRadius: BorderRadius.circular(16),
          border: Border.all(color: color.withValues(alpha: 0.18)),
        ),
        child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Icon(icon, color: color, size: 22),
          const SizedBox(width: 12),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(title, style: TextStyle(fontWeight: FontWeight.w700, color: color == AppColors.muted ? AppColors.ink : color)),
              const SizedBox(height: 3),
              Text(text, style: const TextStyle(color: AppColors.ink, fontSize: 13.5, height: 1.4)),
            ]),
          ),
        ]),
      );
}
