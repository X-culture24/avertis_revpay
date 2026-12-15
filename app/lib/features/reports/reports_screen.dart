import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';

import '../../core/format.dart';
import '../../core/providers.dart';
import '../../core/theme.dart';
import '../../models/models.dart';
import '../../widgets/common.dart';

typedef _Query = ({String period, String? from, String? to});

final _summaryProvider = FutureProvider.autoDispose.family<Json, _Query>(
    (ref, q) => ref.watch(repoProvider).summary(period: q.period, from: q.from, to: q.to));

class ReportsScreen extends ConsumerStatefulWidget {
  const ReportsScreen({super.key});

  @override
  ConsumerState<ReportsScreen> createState() => _ReportsScreenState();
}

class _ReportsScreenState extends ConsumerState<ReportsScreen> {
  _Query _q = (period: 'month', from: null, to: null);

  static const _periods = {'today': 'Today', 'week': '7 days', 'month': '30 days', 'year': '12 months'};

  Future<void> _custom() async {
    final r = await showDateRangePicker(
      context: context,
      firstDate: DateTime(2020),
      lastDate: DateTime.now(),
      helpText: 'Report period',
    );
    if (r != null) setState(() => _q = (period: 'custom', from: apiDay(r.start), to: apiDay(r.end)));
  }

  Future<void> _export() async {
    final s = ref.read(_summaryProvider(_q)).value;
    final from = parseDate(s?['from']), to = parseDate(s?['to']);
    if (!await confirm(context,
        title: 'Export this report?',
        message: 'An Excel file of the invoices in this period will be created for you to share.',
        action: 'Export',
        details: [('From', dateOnly(from)), ('To', dateOnly(to))])) {
      return;
    }
    if (!mounted) return;
    await runAction(context, () async {
      final file = await ref.read(repoProvider).exportExcel(from: s?['from'] as String?, to: s?['to'] as String?);
      if (mounted) await shareFile(context, file, text: 'Invoices report');
      return null;
    });
  }

  @override
  Widget build(BuildContext context) {
    final value = ref.watch(_summaryProvider(_q));
    return Scaffold(
      appBar: AppBar(
        centerTitle: false,
        toolbarHeight: 64,
        title: const Text('Reports', style: TextStyle(fontSize: 26, fontWeight: FontWeight.w700)),
        actions: [
          ActionsMenu(actions: [
            MenuAction('Daily X and Z reports', Icons.lock_clock_rounded, () => context.push('/reports/daily')),
            MenuAction('Custom dates', Icons.date_range, _custom),
            MenuAction('Export to Excel', Icons.table_view_outlined, _export),
            MenuAction('Refresh', Icons.refresh, () => ref.invalidate(_summaryProvider(_q))),
          ]),
        ],
      ),
      body: Column(children: [
        SizedBox(
          height: 48,
          child: ListView(scrollDirection: Axis.horizontal, padding: const EdgeInsets.symmetric(horizontal: 20), children: [
            for (final p in _periods.entries)
              Padding(
                padding: const EdgeInsets.only(right: 8),
                child: ChoiceChip(
                  label: Text(p.value),
                  selected: _q.period == p.key,
                  showCheckmark: false,
                  labelStyle: TextStyle(color: _q.period == p.key ? Colors.white : AppColors.ink),
                  onSelected: (_) => setState(() => _q = (period: p.key, from: null, to: null)),
                ),
              ),
            ChoiceChip(
              label: Text(_q.period == 'custom' ? '${_q.from} → ${_q.to}' : 'Custom'),
              avatar: Icon(Icons.date_range, size: 18, color: _q.period == 'custom' ? Colors.white : AppColors.ink),
              selected: _q.period == 'custom',
              showCheckmark: false,
              labelStyle: TextStyle(color: _q.period == 'custom' ? Colors.white : AppColors.ink),
              onSelected: (_) => _custom(),
            ),
          ]),
        ),
        Expanded(
          child: AsyncBody(
            value: value,
            onRetry: () => ref.invalidate(_summaryProvider(_q)),
            data: (s) => RefreshIndicator(
              onRefresh: () => ref.refresh(_summaryProvider(_q).future),
              child: _Report(s),
            ),
          ),
        ),
      ]),
    );
  }
}

class _Report extends StatelessWidget {
  const _Report(this.s);
  final Json s;

  Widget _dark(String label, String value) => Expanded(
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Text(label, style: const TextStyle(color: Colors.white54, fontSize: 12)),
          const SizedBox(height: 3),
          FittedBox(
            fit: BoxFit.scaleDown,
            alignment: Alignment.centerLeft,
            child: Text(value, style: const TextStyle(color: Colors.white, fontWeight: FontWeight.w600, fontSize: 15)),
          ),
        ]),
      );

  Widget _cell(String value, String label) => Expanded(
        child: Column(children: [
          Text(value, style: const TextStyle(fontSize: 20, fontWeight: FontWeight.w700)),
          const SizedBox(height: 2),
          Text(label, style: const TextStyle(color: AppColors.muted, fontSize: 12)),
        ]),
      );

  List<Json> _list(String k) => ((s[k] as List?) ?? const []).map((e) => (e as Map).cast<String, dynamic>()).toList();

  @override
  Widget build(BuildContext context) {
    final invoices = (s['invoices'] as num?)?.toInt() ?? 0;
    final from = parseDate(s['from']), to = parseDate(s['to']);
    return ListView(padding: const EdgeInsets.fromLTRB(20, 8, 20, 32), children: [
      Container(
        padding: const EdgeInsets.all(22),
        decoration: heroDecoration(),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Text(from == to ? dateOnly(from) : '${dateOnly(from)} – ${dateOnly(to)}',
              style: const TextStyle(color: Colors.white60, fontSize: 13)),
          const SizedBox(height: 14),
          const Text('Sales', style: TextStyle(color: Colors.white60, fontSize: 13)),
          FittedBox(
            fit: BoxFit.scaleDown,
            alignment: Alignment.centerLeft,
            child: Text(money(toDouble(s['revenue'])),
                style: const TextStyle(color: Colors.white, fontSize: 32, fontWeight: FontWeight.w700, letterSpacing: -0.5)),
          ),
          const SizedBox(height: 18),
          Container(height: 1, color: Colors.white12),
          const SizedBox(height: 14),
          Row(children: [
            _dark('VAT', money(toDouble(s['tax']))),
            _dark('Net of VAT', money(toDouble(s['net']))),
          ]),
        ]),
      ),
      const SizedBox(height: 14),
      Card(
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: 16),
          child: Row(children: [
            _cell('$invoices', 'Invoices'),
            Container(width: 1, height: 34, color: AppColors.border),
            _cell('${toDouble(s['success_rate']).toStringAsFixed(0)}%', 'Approved'),
            Container(width: 1, height: 34, color: AppColors.border),
            _cell(compact(toDouble(s['average_invoice'])), 'Avg. sale'),
          ]),
        ),
      ),
      const SizedBox(height: 24),
      if (invoices == 0)
        const Padding(
          padding: EdgeInsets.only(top: 40),
          child: EmptyState(icon: Icons.insights_outlined, title: 'No invoices in this period'),
        )
      else ...[
        SectionCard(title: 'Sales over time', child: _Bars(_list('by_day'))),
        const SizedBox(height: 24),
        SectionCard(
          title: 'Payment methods',
          child: _Breakdown(_list('by_payment_type'), label: paymentLabel),
        ),
        const SizedBox(height: 24),
        SectionCard(
          title: 'VAT by tax type',
          child: _Breakdown(_list('by_tax_type'), label: (k) => '$k · ${taxTypes[k]?.$1 ?? ''}'),
        ),
        const SizedBox(height: 24),
        SectionCard(
          title: 'Top items',
          child: Column(children: [
            for (final (i, it) in _list('top_items').indexed)
              ListTile(
                contentPadding: EdgeInsets.zero,
                dense: true,
                leading: CircleAvatar(
                  radius: 14,
                  backgroundColor: AppColors.ink,
                  child: Text('${i + 1}', style: const TextStyle(fontSize: 12, color: Colors.white, fontWeight: FontWeight.w600)),
                ),
                title: Text('${it['name']}', style: const TextStyle(fontWeight: FontWeight.w600)),
                subtitle: Text('${qty(toDouble(it['quantity']))} sold'),
                trailing: Text(money(toDouble(it['revenue'])), style: const TextStyle(fontWeight: FontWeight.w600)),
              ),
          ]),
        ),
      ],
    ]);
  }
}

/// Revenue per day (per month when the period is long).
class _Bars extends StatelessWidget {
  const _Bars(this.days);
  final List<Json> days;

  @override
  Widget build(BuildContext context) {
    var points = [for (final d in days) (DateTime.tryParse('${d['day']}') ?? DateTime.now(), toDouble(d['revenue']))];
    var label = DateFormat('d/M');
    if (points.length > 62) {
      final months = <DateTime, double>{};
      for (final (d, v) in points) {
        final m = DateTime(d.year, d.month);
        months[m] = (months[m] ?? 0) + v;
      }
      points = [for (final e in months.entries) (e.key, e.value)];
      label = DateFormat('MMM');
    }
    if (points.isEmpty) return const Text('No data', style: TextStyle(color: AppColors.muted));
    final top = points.map((p) => p.$2).fold<double>(0, math.max);
    final best = points.reduce((a, b) => b.$2 > a.$2 ? b : a);
    final every = (points.length / 6).ceil();
    return Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
      Text('Best: ${money(best.$2)} on ${label.format(best.$1)}', style: const TextStyle(color: AppColors.muted, fontSize: 13)),
      const SizedBox(height: 12),
      SizedBox(
        height: 140,
        child: Row(crossAxisAlignment: CrossAxisAlignment.end, children: [
          for (final (d, v) in points)
            Expanded(
              child: Tooltip(
                message: '${label.format(d)}: ${money(v)}',
                child: Padding(
                  padding: EdgeInsets.symmetric(horizontal: points.length > 20 ? 0.5 : 2),
                  child: Align(
                    alignment: Alignment.bottomCenter,
                    child: ConstrainedBox(
                      constraints: const BoxConstraints(maxWidth: 36),
                      child: Container(
                        width: double.infinity,
                        height: top == 0 ? 2 : math.max(2, 140 * v / top),
                        decoration: BoxDecoration(
                          color: v == top && v > 0 ? AppColors.ink : AppColors.faint,
                          borderRadius: const BorderRadius.vertical(top: Radius.circular(6)),
                        ),
                      ),
                    ),
                  ),
                ),
              ),
            ),
        ]),
      ),
      const SizedBox(height: 6),
      Row(children: [
        for (var i = 0; i < points.length; i++)
          Expanded(
            child: i % every == 0
                ? Text(label.format(points[i].$1),
                    softWrap: false, overflow: TextOverflow.visible, style: const TextStyle(fontSize: 10, color: AppColors.muted))
                : const SizedBox.shrink(),
          ),
      ]),
    ]);
  }
}

class _Breakdown extends StatelessWidget {
  const _Breakdown(this.rows, {required this.label});
  final List<Json> rows;
  final String Function(String key) label;

  @override
  Widget build(BuildContext context) {
    final total = rows.fold<double>(0, (s, r) => s + toDouble(r['amount']));
    if (rows.isEmpty) return const Text('No data', style: TextStyle(color: AppColors.muted));
    return Column(children: [
      for (final r in rows)
        Padding(
          padding: const EdgeInsets.symmetric(vertical: 6),
          child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
            Row(children: [
              Expanded(child: Text(label('${r['key']}'))),
              Text(money(toDouble(r['amount'])), style: const TextStyle(fontWeight: FontWeight.w600)),
            ]),
            const SizedBox(height: 4),
            ClipRRect(
              borderRadius: BorderRadius.circular(3),
              child: LinearProgressIndicator(
                value: total == 0 ? 0 : toDouble(r['amount']) / total,
                minHeight: 6,
                color: AppColors.ink,
                backgroundColor: AppColors.surface,
              ),
            ),
            const SizedBox(height: 2),
            Text('${r['invoices']} invoice${r['invoices'] == 1 ? '' : 's'}', style: const TextStyle(color: AppColors.muted, fontSize: 12)),
          ]),
        ),
    ]);
  }
}
