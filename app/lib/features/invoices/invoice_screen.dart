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

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final value = ref.watch(invoiceProvider(id));
    final inv = value.value;
    return Scaffold(
      appBar: AppBar(
        title: Text(inv == null ? 'Invoice' : 'Invoice ${inv.shortNumber}'),
        actions: [
          if (inv != null)
            ActionsMenu(actions: [
              MenuAction('View receipt', Icons.receipt_outlined, () => context.push('/invoices/$id/receipt'),
                  enabled: inv.status == InvoiceStatus.confirmed),
              MenuAction('Share PDF', Icons.picture_as_pdf_outlined, () => _pdf(context, ref, inv)),
              MenuAction('Send to KRA again', Icons.sync, () => _resync(context, ref), enabled: inv.canResync),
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
              Expanded(child: QuickAction(icon: Icons.ios_share_rounded, label: 'Share PDF', onTap: () => _pdf(context, ref, inv))),
              Expanded(
                child: inv.canResync
                    ? QuickAction(icon: Icons.sync_rounded, label: 'Resend', onTap: () => _resync(context, ref))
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
            if (inv.status == InvoiceStatus.failed && inv.error.isNotEmpty) ...[
              const SizedBox(height: 18),
              Container(
                padding: const EdgeInsets.all(14),
                decoration: BoxDecoration(color: AppColors.error.withValues(alpha: 0.07), borderRadius: BorderRadius.circular(16)),
                child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
                  const Icon(Icons.error_outline_rounded, color: AppColors.error, size: 20),
                  const SizedBox(width: 10),
                  Expanded(child: Text(inv.error, style: const TextStyle(color: AppColors.error))),
                ]),
              ),
            ],
            const SizedBox(height: 24),
            SectionCard(
              title: 'Details',
              child: Column(children: [
                InfoRow('Invoice no.', inv.number, selectable: true),
                InfoRow('KRA receipt', inv.receiptNo.isEmpty ? 'Not yet issued' : inv.receiptNo, selectable: true),
                InfoRow('Date', dateTime(inv.transactionDate ?? inv.createdAt)),
                InfoRow('Customer', inv.customerLabel),
                if (inv.customerTin.isNotEmpty) InfoRow('Customer PIN', inv.customerTin),
                InfoRow('Paid by', paymentTypes[inv.paymentType] ?? inv.paymentType),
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
                InfoRow('Total', money(inv.total, currency: inv.currency), bold: true),
              ]),
            ),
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
      inv.status == InvoiceStatus.confirmed ? CircleIcon(icon, size: 68, dark: true) : CircleIcon(icon, size: 68, color: color),
      const SizedBox(height: 14),
      Text(text, style: TextStyle(color: inv.status == InvoiceStatus.confirmed ? AppColors.ink : color, fontWeight: FontWeight.w600)),
      const SizedBox(height: 6),
      FittedBox(
        fit: BoxFit.scaleDown,
        child: Text(money(inv.total, currency: inv.currency),
            style: const TextStyle(fontSize: 34, fontWeight: FontWeight.w700, letterSpacing: -0.5)),
      ),
      const SizedBox(height: 4),
      Text('${inv.customerLabel} · ${dateTime(inv.createdAt)}', style: const TextStyle(color: AppColors.muted, fontSize: 13)),
    ]);
  }
}
