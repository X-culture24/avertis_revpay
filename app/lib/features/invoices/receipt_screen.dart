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
              if (context.mounted) await shareFile(context, file, text: 'Receipt ${inv.receiptNo}');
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

class _Paper extends StatelessWidget {
  const _Paper(this.r);
  final Json r;

  Map<String, dynamic> _m(String k) => (r[k] as Map?)?.cast<String, dynamic>() ?? const {};

  @override
  Widget build(BuildContext context) {
    final store = _m('store_information'), tx = _m('transaction'), tax = _m('tax_information');
    final scu = _m('scu_information'), customer = _m('customer'), footer = _m('footer');
    final items = ((r['items'] as List?) ?? const []).map((e) => (e as Map).cast<String, dynamic>()).toList();
    final currency = '${tx['currency'] ?? 'KES'}';
    const small = TextStyle(fontSize: 12, color: AppColors.muted);
    Widget dashed() => const Padding(
          padding: EdgeInsets.symmetric(vertical: 10),
          child: Text('- - - - - - - - - - - - - - - - - - - - - - - - - - - - - - - - - - - - - -',
              maxLines: 1, overflow: TextOverflow.clip, style: TextStyle(color: AppColors.faint)),
        );
    final qr = '${scu['qr_code'] ?? ''}';

    return Container(
      padding: const EdgeInsets.all(20),
      decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(20), boxShadow: const [
        BoxShadow(color: Color(0x14000000), blurRadius: 12, offset: Offset(0, 4)),
      ]),
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Text('${store['name'] ?? ''}', textAlign: TextAlign.center, style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w800)),
        Text('${store['address'] ?? ''}', textAlign: TextAlign.center, style: small),
        Text('PIN ${store['tin'] ?? ''} · ${store['phone'] ?? ''}', textAlign: TextAlign.center, style: small),
        if (r['is_copy'] == true) ...[
          const SizedBox(height: 10),
          Container(
            padding: const EdgeInsets.all(6),
            decoration: BoxDecoration(border: Border.all(color: AppColors.error, width: 2)),
            child: Text('${r['copy_notice']}', textAlign: TextAlign.center,
                style: const TextStyle(color: AppColors.error, fontWeight: FontWeight.w700)),
          ),
        ],
        dashed(),
        _row('Invoice', '${tx['invoice_no']}', mono: true),
        _row('Receipt', '${tx['receipt_no']}'),
        _row('Date', '${tx['date']}'),
        _row('Customer', '${customer['name']}'),
        if (customer['tin'] != 'N/A') _row('Customer PIN', '${customer['tin']}'),
        dashed(),
        for (final it in items)
          Padding(
            padding: const EdgeInsets.only(bottom: 6),
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text('${it['description']}', style: const TextStyle(fontWeight: FontWeight.w600)),
              Row(children: [
                Expanded(
                  child: Text('${qty(toDouble(it['quantity']))} × ${amount(toDouble(it['unit_price']))}  ${it['tax_type']}',
                      style: small),
                ),
                Text(amount(toDouble(it['total_amount']))),
              ]),
            ]),
          ),
        dashed(),
        _row('Taxable', amount(toDouble(tax['taxable_amount']))),
        for (final t in taxTypes.keys)
          if (toDouble(tax['tax_${t.toLowerCase()}']) != 0) _row('VAT $t (${qty(taxTypes[t]!.$2)}%)', amount(toDouble(tax['tax_${t.toLowerCase()}']))),
        _row('Total tax', amount(toDouble(tax['total_tax']))),
        const SizedBox(height: 4),
        Row(children: [
          const Expanded(child: Text('TOTAL', style: TextStyle(fontSize: 18, fontWeight: FontWeight.w800))),
          Text(money(toDouble(tax['total_amount']), currency: currency),
              style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w800)),
        ]),
        _row('Paid by', '${tx['payment_type']}'),
        dashed(),
        const Text('SCU INFORMATION', style: TextStyle(fontWeight: FontWeight.w700, fontSize: 12)),
        const SizedBox(height: 4),
        _row('Device', '${scu['device_serial']}', mono: true),
        _row('Type', '${scu['device_type']}'),
        _row('Internal data', '${scu['internal_data']}', mono: true),
        _row('Signature', '${scu['receipt_signature']}', mono: true),
        if (qr.isNotEmpty) ...[
          const SizedBox(height: 14),
          Center(
            child: Semantics(
              label: 'KRA verification QR code',
              child: QrImageView(data: qr, size: 180, padding: EdgeInsets.zero, backgroundColor: Colors.white),
            ),
          ),
          const SizedBox(height: 6),
          const Text('Scan to verify with KRA', textAlign: TextAlign.center, style: small),
        ],
        dashed(),
        Text('${footer['compliance_text'] ?? ''}', textAlign: TextAlign.center, style: small),
        const SizedBox(height: 4),
        Text('${footer['company_name'] ?? ''}', textAlign: TextAlign.center, style: small),
      ]),
    );
  }

  Widget _row(String label, String value, {bool mono = false}) => Padding(
        padding: const EdgeInsets.symmetric(vertical: 2),
        child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
          SizedBox(width: 110, child: Text(label, style: const TextStyle(color: AppColors.muted, fontSize: 13))),
          Expanded(
            child: Text(value,
                textAlign: TextAlign.right,
                style: TextStyle(fontSize: mono ? 11 : 13, fontFeatures: mono ? const [FontFeature.tabularFigures()] : null)),
          ),
        ]),
      );
}
