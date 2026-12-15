import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/format.dart';
import '../../core/providers.dart';
import '../../core/theme.dart';
import '../../models/models.dart';
import '../../widgets/common.dart';

final _xProvider = FutureProvider.autoDispose<Json>((ref) => ref.watch(repoProvider).xReport());
final _zListProvider = FutureProvider.autoDispose<List<Json>>((ref) => ref.watch(repoProvider).zReports());
final _zProvider = FutureProvider.autoDispose.family<Json, String>((ref, id) => ref.watch(repoProvider).zReport(id));
final _pluProvider = FutureProvider.autoDispose.family<Json, ({String from, String to})>(
  (ref, q) => ref.watch(repoProvider).pluReport(from: q.from, to: q.to),
);

/// KRA's daily reports (TIS specification v2.0, sections 15 to 18): the X
/// report of sales since the last Z, the Z reports that close each day, and
/// the PLU report of items sold.
class DailyReportsScreen extends ConsumerWidget {
  const DailyReportsScreen({super.key});

  Future<void> _closeDay(BuildContext context, WidgetRef ref) async {
    final x = ref.read(_xProvider).value;
    final r = (x?['report'] as Map?)?.cast<String, dynamic>() ?? const {};
    final sales = (r['sales'] as Map?) ?? const {};
    if (!await confirm(
      context,
      title: 'Close the day?',
      message:
          'This issues a Z report: a permanent record of sales since the last Z report. '
          'The next X report starts from zero.',
      action: 'Issue Z report',
      details: [('Sales', '${sales['count'] ?? 0}'), ('Sales total', money(toDouble(sales['amount'])))],
    )) {
      return;
    }
    if (!context.mounted) return;
    await runAction(context, () async {
      final z = await ref.read(repoProvider).issueZReport();
      ref.invalidate(_xProvider);
      ref.invalidate(_zListProvider);
      final id = '${(z['report'] as Map?)?['id'] ?? ''}';
      if (context.mounted && id.isNotEmpty) context.push('/reports/daily/z/$id');
      return 'Z report issued';
    });
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    return DefaultTabController(
      length: 3,
      child: Scaffold(
        appBar: AppBar(
          title: const Text('Daily reports'),
          bottom: const TabBar(
            labelColor: AppColors.ink,
            indicatorColor: AppColors.ink,
            tabs: [
              Tab(text: 'X report'),
              Tab(text: 'Z reports'),
              Tab(text: 'Items (PLU)'),
            ],
          ),
        ),
        body: TabBarView(
          children: [
            _XTab(onClose: () => _closeDay(context, ref)),
            const _ZList(),
            const _PluTab(),
          ],
        ),
      ),
    );
  }
}

class _XTab extends ConsumerWidget {
  const _XTab({required this.onClose});
  final VoidCallback onClose;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final value = ref.watch(_xProvider);
    return AsyncBody(
      value: value,
      onRetry: () => ref.invalidate(_xProvider),
      data: (x) => RefreshIndicator(
        color: AppColors.ink,
        onRefresh: () => ref.refresh(_xProvider.future),
        child: ListView(
          padding: const EdgeInsets.fromLTRB(20, 16, 20, 32),
          children: [
            const Text('Sales since the last Z report. Viewing it closes nothing.', style: TextStyle(color: AppColors.muted)),
            const SizedBox(height: 14),
            TISReportPaper(x),
            const SizedBox(height: 18),
            FilledButton.icon(
              onPressed: onClose,
              icon: const Icon(Icons.lock_clock_rounded),
              label: const Text('Close the day (Z report)'),
            ),
          ],
        ),
      ),
    );
  }
}

class _ZList extends ConsumerWidget {
  const _ZList();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final value = ref.watch(_zListProvider);
    return AsyncBody(
      value: value,
      onRetry: () => ref.invalidate(_zListProvider),
      data: (list) => list.isEmpty
          ? const EmptyState(
              icon: Icons.lock_clock_rounded,
              title: 'No Z reports yet',
              message: 'Close the day from the X report to issue the first one.',
            )
          : RefreshIndicator(
              color: AppColors.ink,
              onRefresh: () => ref.refresh(_zListProvider.future),
              child: ListView.separated(
                padding: const EdgeInsets.symmetric(vertical: 8),
                itemCount: list.length,
                separatorBuilder: (_, _) => const Divider(height: 1, indent: 20, endIndent: 20),
                itemBuilder: (_, i) {
                  final r = (list[i]['report'] as Map).cast<String, dynamic>();
                  final sales = (r['sales'] as Map?) ?? const {};
                  return ListTile(
                    contentPadding: const EdgeInsets.symmetric(horizontal: 20, vertical: 4),
                    leading: const CircleIcon(Icons.lock_clock_rounded, size: 44),
                    title: Text('Z ${'${r['number']}'.padLeft(4, '0')}', style: const TextStyle(fontWeight: FontWeight.w600)),
                    subtitle: Text('${dateTime(parseDate(r['period_end']))} · ${sales['count'] ?? 0} sales'),
                    trailing: Text(amount(toDouble(sales['amount'])), style: const TextStyle(fontWeight: FontWeight.w700)),
                    onTap: () => context.push('/reports/daily/z/${r['id']}'),
                  );
                },
              ),
            ),
    );
  }
}

/// One issued Z report.
class ZReportScreen extends ConsumerWidget {
  const ZReportScreen({super.key, required this.id});
  final String id;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final value = ref.watch(_zProvider(id));
    return Scaffold(
      appBar: AppBar(title: const Text('Z report')),
      body: AsyncBody(
        value: value,
        onRetry: () => ref.invalidate(_zProvider(id)),
        data: (z) => ListView(padding: const EdgeInsets.fromLTRB(20, 8, 20, 32), children: [TISReportPaper(z)]),
      ),
    );
  }
}

class _PluTab extends ConsumerStatefulWidget {
  const _PluTab();

  @override
  ConsumerState<_PluTab> createState() => _PluTabState();
}

class _PluTabState extends ConsumerState<_PluTab> {
  late DateTimeRange _range = DateTimeRange(start: DateUtils.dateOnly(DateTime.now()), end: DateUtils.dateOnly(DateTime.now()));

  Future<void> _pick() async {
    final r = await showDateRangePicker(
      context: context,
      firstDate: DateTime(2020),
      lastDate: DateTime.now(),
      initialDateRange: _range,
      helpText: 'Items sold between',
    );
    if (r != null) setState(() => _range = r);
  }

  @override
  Widget build(BuildContext context) {
    final q = (from: apiDay(_range.start), to: apiDay(_range.end));
    final value = ref.watch(_pluProvider(q));
    final same = DateUtils.isSameDay(_range.start, _range.end);
    return Column(
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(20, 14, 20, 6),
          child: Row(
            children: [
              Expanded(
                child: Text(
                  same ? dateOnly(_range.start) : '${dateOnly(_range.start)} – ${dateOnly(_range.end)}',
                  style: const TextStyle(fontWeight: FontWeight.w600),
                ),
              ),
              TextButton.icon(onPressed: _pick, icon: const Icon(Icons.date_range, size: 18), label: const Text('Change')),
            ],
          ),
        ),
        Expanded(
          child: AsyncBody(
            value: value,
            onRetry: () => ref.invalidate(_pluProvider(q)),
            data: (p) {
              final items = ((p['items'] as List?) ?? const []).map((e) => (e as Map).cast<String, dynamic>()).toList();
              if (items.isEmpty) {
                return const EmptyState(
                  icon: Icons.inventory_2_outlined,
                  title: 'No items sold',
                  message: 'Nothing was sold in this period.',
                );
              }
              final total = items.fold<double>(0, (s, it) => s + toDouble(it['amount']));
              return ListView(
                padding: const EdgeInsets.fromLTRB(20, 4, 20, 32),
                children: [
                  _Paper(
                    children: [
                      _Head(
                        title: '${p['title']}',
                        tradeName: '${p['trade_name']}',
                        tin: '${p['tin']}',
                        designation: '${p['tis_designation']}',
                      ),
                      _line('From', dateTime(parseDate(p['from']))),
                      _line('To', dateTime(parseDate(p['to']))),
                      const _Rule(),
                      for (final it in items) ...[
                        Text('${it['item_name']}', style: const TextStyle(fontWeight: FontWeight.w600)),
                        Text(
                          '${it['item_code']} · ${amount(toDouble(it['unit_price']))} · ${it['tax_type']} ${qty(toDouble(it['tax_rate']))}%',
                          style: const TextStyle(color: AppColors.muted, fontSize: 12),
                        ),
                        _line('Sold', qty(toDouble(it['quantity_sold']))),
                        if (toDouble(it['quantity_returned']) != 0) _line('Credited', qty(toDouble(it['quantity_returned']))),
                        _line('Amount', amount(toDouble(it['amount']))),
                        _line('Stock left', it['remaining_stock'] == null ? 'Not tracked' : '${it['remaining_stock']}'),
                        const SizedBox(height: 10),
                      ],
                      const _Rule(),
                      _line('TOTAL', money(total), bold: true),
                    ],
                  ),
                ],
              );
            },
          ),
        ),
      ],
    );
  }
}

/// An X or Z report laid out with the contents KRA lists in sections 15.1 and 16.1.
class TISReportPaper extends StatelessWidget {
  const TISReportPaper(this.view, {super.key});
  final Json view;

  @override
  Widget build(BuildContext context) {
    final r = (view['report'] as Map?)?.cast<String, dynamic>() ?? const {};
    Map g(String k) => (r[k] as Map?) ?? const {};
    final taxes = ((r['tax_lines'] as List?) ?? const []).map((e) => (e as Map).cast<String, dynamic>()).toList();
    final pays = ((r['payments'] as List?) ?? const []).map((e) => (e as Map).cast<String, dynamic>()).toList();
    final start = parseDate(r['period_start']);
    String grp(String k) => '${g(k)['count'] ?? 0} · ${amount(toDouble(g(k)['amount']))}';
    String rate(Json t) => '${t['tax_type']} ${t['tax_type'] == 'A' ? 'EX' : '${qty(toDouble(t['rate']))}%'}';
    return _Paper(
      children: [
        _Head(
          title: '${view['title']}',
          tradeName: '${view['trade_name']}',
          tin: '${view['tin']}',
          designation: '${view['tis_designation']}',
        ),
        if (r['number'] != null) _line('Z number', '${r['number']}'.padLeft(4, '0')),
        _line('Date', dateTime(parseDate(r['generated_at']))),
        _line('Period from', start == null ? 'First receipt' : dateTime(start)),
        _line('Period to', dateTime(parseDate(r['period_end']))),
        const _Rule(),
        _line('Sales (NS)', money(toDouble(g('sales')['amount'])), bold: true),
        _line('Number of sales', '${g('sales')['count'] ?? 0}'),
        _line('Credit notes (NC)', money(toDouble(g('credit_notes')['amount'])), bold: true),
        _line('Number of credit notes', '${g('credit_notes')['count'] ?? 0}'),
        const _Rule(),
        const _Sub('TAX BY RATE'),
        if (taxes.isEmpty) _line('No taxable sales', ''),
        for (final t in taxes) ...[
          _line('NS taxable ${rate(t)}', amount(toDouble(t['sales_taxable']))),
          _line('NS tax ${rate(t)}', amount(toDouble(t['sales_tax']))),
          _line('NC taxable ${rate(t)}', amount(toDouble(t['credit_taxable']))),
          _line('NC tax ${rate(t)}', amount(toDouble(t['credit_tax']))),
        ],
        const _Rule(),
        const _Sub('PAYMENTS'),
        if (pays.isEmpty) _line('No payments', ''),
        for (final p in pays) ...[
          _line('NS ${paymentLabel('${p['payment_type']}')}', amount(toDouble(p['sales']))),
          if (toDouble(p['credit_notes']) != 0) _line('NC ${paymentLabel('${p['payment_type']}')}', amount(toDouble(p['credit_notes']))),
        ],
        const _Rule(),
        _line('Opening deposit', amount(toDouble(r['opening_deposit']))),
        _line('Items sold', qty(toDouble(r['items_sold']))),
        _line('Copies (CS/CC)', grp('copies')),
        _line('Training (TS/TC)', grp('training')),
        _line('Proforma (PS)', grp('proforma')),
        _line('Discounts', amount(toDouble(r['discounts']))),
        _line('Other reductions', amount(toDouble(r['other_reductions']))),
        _line('Incomplete sales', '${r['incomplete_sales'] ?? 0}'),
        const _Rule(),
        _line('Reverse invoices (purchases)', grp('reverse_invoices')),
      ],
    );
  }
}

class _Paper extends StatelessWidget {
  const _Paper({required this.children});
  final List<Widget> children;

  @override
  Widget build(BuildContext context) => Container(
    padding: const EdgeInsets.all(20),
    decoration: BoxDecoration(
      color: Colors.white,
      borderRadius: BorderRadius.circular(20),
      boxShadow: const [BoxShadow(color: Color(0x14000000), blurRadius: 12, offset: Offset(0, 4))],
    ),
    child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: children),
  );
}

class _Head extends StatelessWidget {
  const _Head({required this.title, required this.tradeName, required this.tin, required this.designation});
  final String title, tradeName, tin, designation;

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      Text(
        tradeName,
        textAlign: TextAlign.center,
        style: const TextStyle(fontSize: 17, fontWeight: FontWeight.w800),
      ),
      Text(
        'PIN: $tin',
        textAlign: TextAlign.center,
        style: const TextStyle(color: AppColors.muted, fontSize: 12),
      ),
      const SizedBox(height: 8),
      Text(
        title,
        textAlign: TextAlign.center,
        style: const TextStyle(fontWeight: FontWeight.w800, letterSpacing: 1),
      ),
      Text(
        designation,
        textAlign: TextAlign.center,
        style: const TextStyle(color: AppColors.muted, fontSize: 12),
      ),
      const _Rule(),
    ],
  );
}

class _Sub extends StatelessWidget {
  const _Sub(this.text);
  final String text;

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(bottom: 4),
    child: Text(text, style: const TextStyle(fontWeight: FontWeight.w700, fontSize: 12, letterSpacing: 0.5)),
  );
}

class _Rule extends StatelessWidget {
  const _Rule();

  @override
  Widget build(BuildContext context) => const Padding(padding: EdgeInsets.symmetric(vertical: 8), child: Divider(height: 1));
}

Widget _line(String label, String value, {bool bold = false}) => Padding(
  padding: const EdgeInsets.symmetric(vertical: 2.5),
  child: Row(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      Expanded(
        child: Text(
          label,
          style: TextStyle(color: bold ? AppColors.ink : AppColors.muted, fontSize: 13.5, fontWeight: bold ? FontWeight.w600 : null),
        ),
      ),
      Text(
        value,
        style: TextStyle(fontSize: bold ? 15 : 13.5, fontWeight: bold ? FontWeight.w700 : FontWeight.w500),
      ),
    ],
  ),
);
