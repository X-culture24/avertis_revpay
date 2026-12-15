import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:qr_flutter/qr_flutter.dart';

import '../../core/format.dart';
import '../../core/providers.dart';
import '../../core/theme.dart';
import '../../models/models.dart';
import '../../widgets/common.dart';

final _receiptProvider = FutureProvider.autoDispose.family<Json, String>((ref, id) => ref.watch(repoProvider).receipt(id));

/// The KRA receipt as the customer sees it, with the verification QR code.
class ReceiptScreen extends ConsumerWidget {
  const ReceiptScreen({super.key, required this.id});
  final String id;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final value = ref.watch(_receiptProvider(id));
    return Scaffold(
      backgroundColor: AppColors.surface,
      appBar: AppBar(
        backgroundColor: AppColors.surface,
        title: const Text('Receipt'),
        actions: [
          IconButton(
            tooltip: 'Share PDF',
            icon: const Icon(Icons.ios_share),
            onPressed: () => runAction(context, () async {
              final inv = await ref.read(invoiceProvider(id).future);
              final file = await ref.read(repoProvider).invoicePdf(inv);
              if (context.mounted) await shareFile(context, file, text: '${inv.kind} ${inv.cuInvoiceNo.isEmpty ? inv.number : inv.cuInvoiceNo}');
              return null;
            }),
          ),
        ],
      ),
      body: AsyncBody(
        value: value,
        onRetry: () => ref.invalidate(_receiptProvider(id)),
        data: (r) => ListView(padding: const EdgeInsets.fromLTRB(20, 8, 20, 32), children: [_Paper(r)]),
      ),
    );
  }
}

/// The receipt laid out as KRA's TIS specification (v2.0) describes it:
/// business header, title, buyer, items with tax marks, totals, the tax
/// table, then the SCU and TIS information blocks.
/// The receipt laid out as KRA's TIS specification v2.0 describes it:
/// business header, title, buyer, items with tax marks, totals, the tax
/// table, then the SCU and TIS information blocks.
class _Paper extends StatelessWidget {
  const _Paper(this.r);
  final Json r;

  Map<String, dynamic> _m(String k) => (r[k] as Map?)?.cast<String, dynamic>() ?? const {};
  String _s(Map<String, dynamic> m, String k) => '${m[k] ?? ''}';

  @override
  Widget build(BuildContext context) {
    final store = _m('store_information'), tx = _m('transaction'), tax = _m('tax_information');
    final scu = _m('scu_information'), tis = _m('tis_information'), customer = _m('customer'), seller = _m('seller');
    final footer = _m('footer');
    final items = ((r['items'] as List?) ?? const []).map((e) => (e as Map).cast<String, dynamic>()).toList();
    final table = ((r['tax_table'] as List?) ?? const []).map((e) => (e as Map).cast<String, dynamic>()).toList();
    final currency = '${tx['currency'] ?? 'KES'}';
    final reverse = seller.isNotEmpty;
    final notice = '${r['notice'] ?? ''}';
    final signed = scu['signed'] == true;
    final qr = '${scu['qr_code'] ?? ''}';
    const small = TextStyle(fontSize: 12, color: AppColors.muted);
    const heading = TextStyle(fontWeight: FontWeight.w700, fontSize: 12, letterSpacing: 0.5);
    const totalSize = 18.0;
    // Section 11: the designations are at least twice the size of the amount.
    const noticeStyle = TextStyle(color: AppColors.error, fontWeight: FontWeight.w900, fontSize: totalSize * 2, height: 1.1);
    Widget dashed() => const Padding(
      padding: EdgeInsets.symmetric(vertical: 10),
      child: Text(
        '- - - - - - - - - - - - - - - - - - - - - - - - - - - - - - - - - - - - - -',
        maxLines: 1,
        overflow: TextOverflow.clip,
        style: TextStyle(color: AppColors.faint),
      ),
    );
    Widget big(String text) => FittedBox(
      fit: BoxFit.scaleDown,
      child: Text(text, textAlign: TextAlign.center, style: noticeStyle),
    );

    final paper = Container(
      padding: const EdgeInsets.all(20),
      decoration: BoxDecoration(
        color: Colors.white,
        borderRadius: BorderRadius.circular(20),
        boxShadow: const [BoxShadow(color: Color(0x14000000), blurRadius: 12, offset: Offset(0, 4))],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            _s(store, 'name'),
            textAlign: TextAlign.center,
            style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w800),
          ),
          Text(_s(store, 'address'), textAlign: TextAlign.center, style: small),
          Text('PIN: ${_s(store, 'tin')}', textAlign: TextAlign.center, style: small),
          const SizedBox(height: 10),
          Text(
            '${r['title'] ?? 'TAX INVOICE'}',
            textAlign: TextAlign.center,
            style: const TextStyle(fontWeight: FontWeight.w800, letterSpacing: 1),
          ),
          if ('${r['original_cu_invoice_no'] ?? ''}'.isNotEmpty) ...[
            const SizedBox(height: 4),
            _row('ORIGINAL CU INVOICE NO.', '${r['original_cu_invoice_no']}', mono: true),
          ],
          // Section 11: below the header, above the items.
          if (notice.isNotEmpty) ...[const SizedBox(height: 8), big(notice)],
          dashed(),
          if (reverse) ...[
            _row('Seller', _s(seller, 'name')),
            if (_s(seller, 'tin') != 'N/A') _row('Seller PIN', _s(seller, 'tin')),
            if (_s(seller, 'invoice_no').isNotEmpty) _row('Seller\'s invoice', _s(seller, 'invoice_no')),
          ] else ...[
            _row('Buyer', _s(customer, 'name')),
            if (_s(customer, 'tin') != 'N/A') _row('Buyer PIN', _s(customer, 'tin')),
          ],
          dashed(),
          for (final it in items)
            Padding(
              padding: const EdgeInsets.only(bottom: 6),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text('${it['description']}', style: const TextStyle(fontWeight: FontWeight.w600)),
                  Row(
                    children: [
                      Expanded(child: Text('${amount(toDouble(it['unit_price']))} × ${qty(toDouble(it['quantity']))}', style: small)),
                      Text('${amount(toDouble(it['total_amount']))} ${it['tax_label'] ?? it['tax_type']}'),
                    ],
                  ),
                ],
              ),
            ),
          dashed(),
          Row(
            children: [
              const Expanded(
                child: Text(
                  'TOTAL',
                  style: TextStyle(fontSize: totalSize, fontWeight: FontWeight.w800),
                ),
              ),
              Text(
                money(toDouble(tax['total_amount']), currency: currency),
                style: const TextStyle(fontSize: totalSize, fontWeight: FontWeight.w800),
              ),
            ],
          ),
          for (final t in table) ...[
            _row('TOTAL ${t['type'] == 'A' ? 'A-EX' : '${t['type']}-${t['label']}'}', amount(toDouble(t['taxable']))),
            if (toDouble(t['rate']) > 0) _row('TOTAL TAX ${t['type']}', amount(toDouble(t['tax']))),
          ],
          _row('TOTAL TAX', amount(toDouble(tax['total_tax']))),
          // Section 11: below the amount totals.
          if (notice.isNotEmpty) ...[const SizedBox(height: 8), big('${r['copy_notice'] ?? 'THIS IS NOT AN OFFICIAL RECEIPT'}')],
          dashed(),
          _row(_s(tx, 'payment_type').toUpperCase(), amount(toDouble(tax['total_amount']))),
          _row('ITEMS NUMBER', '${r['items_count'] ?? items.length}'),
          dashed(),
          if (!reverse) ...[
            const Text('SCU INFORMATION', style: heading),
            const SizedBox(height: 4),
            if (signed) ...[
              _row('Date', '${scu['date']}'),
              _row('Time', '${scu['time']}'),
              _row('SCU ID', '${scu['scu_id']}', mono: true),
              _row('CU INVOICE NO.', '${scu['cu_invoice_no']}', mono: true),
              _row('Receipt no.', '${scu['receipt_counter']}', mono: true),
              const SizedBox(height: 4),
              const Text('Internal Data:', style: small),
              Text('${scu['internal_data']}', style: const TextStyle(fontSize: 12, fontFamily: 'monospace')),
              const SizedBox(height: 4),
              const Text('Receipt Signature:', style: small),
              Text('${scu['receipt_signature']}', style: const TextStyle(fontSize: 12, fontFamily: 'monospace')),
            ] else
              Text('${scu['status'] ?? 'Awaiting KRA'}', style: small),
            if (qr.isNotEmpty) ...[
              const SizedBox(height: 14),
              Center(
                child: Semantics(
                  label: 'KRA verification QR code',
                  child: QrImageView(data: qr, size: 170, padding: EdgeInsets.zero, backgroundColor: Colors.white),
                ),
              ),
              const SizedBox(height: 6),
              const Text('Scan to verify with KRA', textAlign: TextAlign.center, style: small),
            ],
            dashed(),
          ] else ...[
            const Text('KRA', style: heading),
            const SizedBox(height: 4),
            Text('Recorded with KRA as a purchase by ${_s(store, 'name')}.', style: small),
            dashed(),
          ],
          _row('RECEIPT NUMBER', _s(tis, 'receipt_number'), mono: true),
          _row('DATE', _s(tis, 'date')),
          _row('TIME', _s(tis, 'time')),
          dashed(),
          Text(_s(footer, 'compliance_text'), textAlign: TextAlign.center, style: small),
          const SizedBox(height: 4),
          Text(_s(footer, 'company_name'), textAlign: TextAlign.center, style: small),
        ],
      ),
    );
    if (notice.isEmpty) return paper;
    // Section 11: and as a watermark.
    return Stack(
      children: [
        paper,
        Positioned.fill(
          child: IgnorePointer(
            child: Center(
              child: Transform.rotate(
                angle: -0.6,
                child: Text(
                  notice,
                  style: TextStyle(fontSize: 64, fontWeight: FontWeight.w900, color: AppColors.error.withValues(alpha: 0.10)),
                ),
              ),
            ),
          ),
        ),
      ],
    );
  }

  Widget _row(String label, String value, {bool mono = false}) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 2),
    child: Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Expanded(
          flex: 5,
          child: Text(label, style: const TextStyle(color: AppColors.muted, fontSize: 13)),
        ),
        Expanded(
          flex: 6,
          child: Text(
            value,
            textAlign: TextAlign.right,
            style: TextStyle(fontSize: mono ? 12 : 13, fontFeatures: mono ? const [FontFeature.tabularFigures()] : null),
          ),
        ),
      ],
    ),
  );
}
