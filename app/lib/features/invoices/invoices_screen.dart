import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/api.dart';
import '../../core/format.dart';
import '../../core/providers.dart';
import '../../core/theme.dart';
import '../../models/models.dart';
import '../../widgets/common.dart';
import 'invoice_tile.dart';

class InvoicesScreen extends ConsumerStatefulWidget {
  const InvoicesScreen({super.key});

  @override
  ConsumerState<InvoicesScreen> createState() => _InvoicesScreenState();
}

class _InvoicesScreenState extends ConsumerState<InvoicesScreen> {
  static const _pageSize = 20;
  final _search = TextEditingController();
  final _scroll = ScrollController();
  Timer? _debounce;
  String _status = '';
  final List<Invoice> _items = [];
  int _page = 0, _count = 0;
  bool _more = true, _loading = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _scroll.addListener(() {
      if (_scroll.position.extentAfter < 400) _load();
    });
    _reload();
  }

  @override
  void dispose() {
    _debounce?.cancel();
    _search.dispose();
    _scroll.dispose();
    super.dispose();
  }

  Future<void> _reload() async {
    setState(() {
      _items.clear();
      _page = 0;
      _more = true;
      _error = null;
    });
    await _load(force: true);
  }

  Future<void> _load({bool force = false}) async {
    if ((_loading && !force) || !_more) return;
    _loading = true;
    final query = (_status, _search.text.trim());
    try {
      final r = await ref.read(repoProvider).invoices(page: _page + 1, limit: _pageSize, status: _status, search: query.$2);
      if (!mounted || query != (_status, _search.text.trim())) return; // filters changed meanwhile
      setState(() {
        _items.addAll(r.items);
        _page++;
        _count = r.count;
        _more = r.more;
      });
    } catch (e) {
      if (mounted) setState(() => _error = ApiException.from(e).message);
    } finally {
      _loading = false;
      if (mounted) setState(() {});
    }
  }

  void _onSearch(String _) {
    _debounce?.cancel();
    _debounce = Timer(const Duration(milliseconds: 400), _reload);
  }

  Future<void> _export() async {
    final range = await showDateRangePicker(
      context: context,
      firstDate: DateTime(2020),
      lastDate: DateTime.now(),
      initialDateRange: DateTimeRange(start: DateTime.now().subtract(const Duration(days: 30)), end: DateTime.now()),
      helpText: 'Invoices to export',
    );
    if (range == null || !mounted) return;
    if (!await confirm(context,
        title: 'Export invoices?',
        message: 'An Excel file of these invoices will be created for you to share.',
        action: 'Export',
        details: [('From', dateOnly(range.start)), ('To', dateOnly(range.end))])) {
      return;
    }
    if (!mounted) return;
    await runAction(context, () async {
      final file = await ref.read(repoProvider).exportExcel(from: apiDay(range.start), to: apiDay(range.end));
      if (mounted) await shareFile(context, file, text: 'Invoices ${dateOnly(range.start)} – ${dateOnly(range.end)}');
      return null;
    });
  }

  Future<void> _retryAll() async {
    if (!await confirm(context, title: 'Retry failed invoices?', message: 'All failed invoices will be sent to KRA again.', action: 'Retry')) {
      return;
    }
    if (!mounted) return;
    if (await runAction(context, () => ref.read(repoProvider).retryAll())) {
      ref.invalidate(dashboardProvider);
      await _reload();
    }
  }

  @override
  Widget build(BuildContext context) {
    const filters = {'': 'All', 'confirmed': 'Approved', 'pending': 'Pending', 'retry': 'Retrying', 'failed': 'Failed'};
    return Scaffold(
      appBar: AppBar(
        centerTitle: false,
        toolbarHeight: 64,
        title: const Text('Invoices', style: TextStyle(fontSize: 26, fontWeight: FontWeight.w700)),
        actions: [
          ActionsMenu(actions: [
            MenuAction('New invoice', Icons.add, () => context.push('/invoices/new')),
            MenuAction('Reverse invoice', Icons.swap_horiz_rounded, () => context.push('/invoices/reverse')),
            MenuAction('Export to Excel', Icons.table_view_outlined, _export),
            MenuAction('Retry failed invoices', Icons.sync_problem_outlined, _retryAll),
            MenuAction('Refresh', Icons.refresh, _reload),
          ]),
        ],
      ),
      body: Column(children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(20, 0, 20, 10),
          child: TextField(
            controller: _search,
            onChanged: _onSearch,
            textInputAction: TextInputAction.search,
            decoration: InputDecoration(
              hintText: 'Search number, customer or receipt',
              prefixIcon: const Icon(Icons.search_rounded),
              suffixIcon: _search.text.isEmpty
                  ? null
                  : IconButton(
                      tooltip: 'Clear search',
                      icon: const Icon(Icons.close),
                      onPressed: () {
                        _search.clear();
                        _reload();
                      }),
            ),
          ),
        ),
        SizedBox(
          height: 44,
          child: ListView(scrollDirection: Axis.horizontal, padding: const EdgeInsets.symmetric(horizontal: 20), children: [
            for (final f in filters.entries)
              Padding(
                padding: const EdgeInsets.only(right: 8),
                child: ChoiceChip(
                  label: Text(f.value),
                  selected: _status == f.key,
                  showCheckmark: false,
                  labelStyle: TextStyle(color: _status == f.key ? Colors.white : AppColors.ink),
                  onSelected: (_) {
                    _status = f.key;
                    _reload();
                  },
                ),
              ),
          ]),
        ),
        Expanded(child: _body()),
      ]),
    );
  }

  Widget _body() {
    if (_items.isEmpty && _loading) return const Center(child: CircularProgressIndicator());
    if (_items.isEmpty && _error != null) return ErrorState(message: _error!, onRetry: _reload);
    if (_items.isEmpty) {
      final filtered = _status.isNotEmpty || _search.text.isNotEmpty;
      return RefreshIndicator(
        onRefresh: _reload,
        child: ListView(children: [
          const SizedBox(height: 80),
          EmptyState(
            icon: Icons.receipt_long_outlined,
            title: filtered ? 'No matching invoices' : 'No invoices yet',
            message: filtered ? 'Try another search or filter.' : 'Invoices you issue appear here.',
          ),
        ]),
      );
    }
    // Flatten into day headers and invoices, newest first as the API sends them.
    final rows = <Object>[];
    String? last;
    for (final inv in _items) {
      final label = dayLabel(inv.createdAt);
      if (label != last) rows.add(label);
      last = label;
      rows.add(inv);
    }
    return RefreshIndicator(
      color: AppColors.ink,
      onRefresh: _reload,
      child: ListView.builder(
        controller: _scroll,
        padding: const EdgeInsets.only(bottom: 32),
        itemCount: rows.length + 2,
        itemBuilder: (_, i) {
          if (i == 0) {
            return Padding(
              padding: const EdgeInsets.fromLTRB(20, 6, 20, 0),
              child: Text('$_count invoice${_count == 1 ? '' : 's'}', style: const TextStyle(color: AppColors.muted, fontSize: 13)),
            );
          }
          if (i == rows.length + 1) {
            if (_error != null) {
              return TextButton(onPressed: _load, child: const Text('Could not load more. Tap to retry.'));
            }
            return _more
                ? const Padding(padding: EdgeInsets.all(20), child: Center(child: CircularProgressIndicator(strokeWidth: 2.5)))
                : const SizedBox(height: 16);
          }
          final row = rows[i - 1];
          return row is String ? DayHeader(row) : InvoiceTile(row as Invoice, showDay: false);
        },
      ),
    );
  }
}
