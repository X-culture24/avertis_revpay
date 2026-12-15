import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api.dart';
import '../../core/format.dart';
import '../../core/providers.dart';
import '../../core/theme.dart';
import '../../models/models.dart';
import '../../widgets/common.dart';
import '../../widgets/result_screen.dart';

/// A line on the invoice being written. Prices exclude VAT, as on the server.
class Line {
  Line({required this.name, this.code = '', required this.quantity, required this.price, this.taxType = defaultTaxType, this.unit = 'PCS'});
  String name, code, taxType, unit;
  double quantity, price;

  /// Same rounding as the server: net = round(qty × price), tax = round(net × rate).
  int get netCents => (quantity * (price * 100).round()).round();
  int get taxCents => (netCents * taxTypes[taxType]!.$2 / 100).round();
  int get totalCents => netCents + taxCents;

  Json toJson() => {
        'item_name': name,
        if (code.isNotEmpty) 'item_code': code,
        'quantity': quantity.toString(),
        'unit_price': price.toStringAsFixed(2),
        'tax_type': taxType,
        'unit_of_measure': unit,
      };
}

/// A new invoice, or with [reverse] a reverse invoice: the business issues
/// the invoice for a purchase from a seller who cannot issue an eTIMS invoice
/// (a farmer, say), and KRA records it as the business's purchase.
class CreateInvoiceScreen extends ConsumerStatefulWidget {
  const CreateInvoiceScreen({super.key, this.reverse = false});
  final bool reverse;

  @override
  ConsumerState<CreateInvoiceScreen> createState() => _CreateInvoiceScreenState();
}

class _CreateInvoiceScreenState extends ConsumerState<CreateInvoiceScreen> {
  final _customer = TextEditingController();
  final _customerTin = TextEditingController();
  final _sellerInvoice = TextEditingController();
  final _tinKey = GlobalKey<FormFieldState<String>>();
  final _nameKey = GlobalKey<FormFieldState<String>>();
  final List<Line> _lines = [];
  String _payment = 'CASH';
  bool _done = false; // issued: leave without asking
  bool _busy = false;

  @override
  void dispose() {
    _customer.dispose();
    _customerTin.dispose();
    _sellerInvoice.dispose();
    super.dispose();
  }

  int get _net => _lines.fold(0, (s, l) => s + l.netCents);
  int get _tax => _lines.fold(0, (s, l) => s + l.taxCents);

  Future<void> _editLine([int? index]) async {
    final line = await showModalBottomSheet<Line>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      showDragHandle: true,
      builder: (_) => _LineSheet(initial: index == null ? null : _lines[index]),
    );
    if (line == null) return;
    setState(() => index == null ? _lines.add(line) : _lines[index] = line);
  }

  /// Adds several catalogue items at once, each with its quantity.
  Future<void> _pickMany() async {
    final picked = await showModalBottomSheet<List<Line>>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      showDragHandle: true,
      builder: (_) => const _PickItemsSheet(),
    );
    if (picked == null || picked.isEmpty) return;
    setState(() {
      for (final l in picked) {
        // The same item again adds to its quantity.
        final same = _lines.where((x) => x.code.isNotEmpty && x.code == l.code && x.price == l.price).firstOrNull;
        if (same != null) {
          same.quantity += l.quantity;
        } else {
          _lines.add(l);
        }
      }
    });
    if (mounted && picked.any((l) => l.price == 0)) toast(context, 'Some items have no price yet: tap them to set it.');
  }

  Future<void> _submit() async {
    if (_lines.isEmpty) {
      toast(context, 'Add at least one item', error: true);
      return;
    }
    final nameOk = _nameKey.currentState?.validate() ?? true;
    if (_tinKey.currentState?.validate() == false || !nameOk) return;
    final customer = _customer.text.trim();
    final sandbox = ref.read(sessionProvider).value?.company?.sandbox ?? false;
    final reverse = widget.reverse;
    if (!await confirm(context,
        title: reverse ? 'Issue this reverse invoice?' : 'Issue this invoice?',
        message: (reverse
                ? 'KRA records it straight away as your purchase from $customer. It cannot be edited afterwards.'
                : 'It will be sent to KRA straight away. An issued invoice cannot be edited; issue a credit note to reverse it.') +
            (sandbox ? '\n\nSandbox: this is a test sent to KRA\'s sandbox, not a valid tax invoice.' : ''),
        action: 'Issue',
        details: [
          (reverse ? 'Seller' : 'Customer', customer.isEmpty ? 'Walk-in customer' : customer),
          if (reverse && _customerTin.text.trim().isNotEmpty) ('Seller PIN', _customerTin.text.trim().toUpperCase()),
          if (reverse && _sellerInvoice.text.trim().isNotEmpty) ('Seller\'s invoice', _sellerInvoice.text.trim()),
          ('Items', '${_lines.length}'),
          ('Paid by', paymentLabel(_payment)),
          ('Total', money((_net + _tax) / 100)),
        ])) {
      return;
    }
    if (!mounted) return;
    setState(() => _busy = true);
    try {
      final r = await ref.read(repoProvider).createInvoice({
        if (_customer.text.trim().isNotEmpty) 'customer_name': _customer.text.trim(),
        if (_customerTin.text.trim().isNotEmpty) 'customer_tin': _customerTin.text.trim().toUpperCase(),
        if (reverse) 'transaction_type': 'purchase',
        if (reverse && _sellerInvoice.text.trim().isNotEmpty) 'supplier_invoice_no': _sellerInvoice.text.trim(),
        'payment_type': _payment,
        'items': [for (final l in _lines) l.toJson()],
      });
      ref.invalidate(dashboardProvider);
      ref.invalidate(recentInvoicesProvider);
      if (!mounted) return;
      final inv = r.invoice;
      final details = [
        (reverse ? 'Seller' : 'Customer', inv.customerLabel),
        ('Amount', money(inv.total, currency: inv.currency)),
        if (inv.cuInvoiceNo.isNotEmpty) ('CU invoice no.', inv.cuInvoiceNo),
        ('Invoice no.', inv.shortNumber),
      ];
      final (kind, title, message) = switch (inv.status) {
        InvoiceStatus.confirmed when reverse =>
          (ResultKind.success, 'Reverse invoice recorded', 'KRA recorded the purchase. Share the invoice with the seller.'),
        InvoiceStatus.confirmed => (ResultKind.success, 'Invoice approved', 'KRA approved your invoice. The receipt is ready to share.'),
        InvoiceStatus.failed => (ResultKind.failed, 'KRA did not accept it',
            r.message.isEmpty ? 'The invoice was saved. Open it to see why, then resend.' : r.message),
        _ => (ResultKind.pending, 'Invoice saved', r.message.isEmpty ? 'It will be sent to KRA automatically.' : r.message),
      };
      _done = true;
      showResult(
        context,
        ResultArgs(
            kind: kind,
            title: title,
            message: '$message${sandbox ? '\n\nSandbox: not a valid tax invoice until your business is approved for KRA production.' : ''}',
            details: details, primaryLabel: 'View invoice', primaryLocation: '/invoices/${inv.id}'),
        replace: true,
      );
    } catch (e) {
      if (!mounted) return;
      final err = ApiException.from(e);
      final detail = err.fields.values.isEmpty ? '' : '\n${err.fields.entries.map((e) => '${e.key}: ${e.value}').join('\n')}';
      toast(context, '${err.message}$detail', error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return PopScope(
      // While sending, stay; with items added, ask first.
      canPop: _done || (_lines.isEmpty && !_busy),
      onPopInvokedWithResult: (didPop, _) async {
        if (didPop || _busy) return;
        if (await confirm(context,
                title: widget.reverse ? 'Discard reverse invoice?' : 'Discard invoice?',
                message: 'The items you added will be lost.',
                action: 'Discard',
                destructive: true) &&
            context.mounted) {
          Navigator.of(context).pop();
        }
      },
      child: Scaffold(
        appBar: AppBar(title: Text(widget.reverse ? 'Reverse invoice' : 'New invoice')),
        body: ListView(padding: const EdgeInsets.fromLTRB(20, 8, 20, 20), children: [
          if (widget.reverse) ...[
            const Text(
              'For buying from a seller who cannot issue an eTIMS invoice, such as a farmer. '
              'You issue the invoice for them, and KRA records it as your purchase.',
              style: TextStyle(color: AppColors.muted, height: 1.4),
            ),
            const SizedBox(height: 16),
          ],
          SectionCard(
            title: widget.reverse ? 'Seller' : 'Customer',
            padding: const EdgeInsets.all(14),
            child: Column(children: [
              if (widget.reverse)
                TextFormField(
                  key: _nameKey,
                  controller: _customer,
                  textCapitalization: TextCapitalization.words,
                  decoration: const InputDecoration(labelText: 'Seller name', hintText: 'e.g. Wanjiku Farm'),
                  validator: (v) => (v ?? '').trim().isEmpty ? 'Enter the seller\'s name' : null,
                )
              else
                TextField(
                  controller: _customer,
                  textCapitalization: TextCapitalization.words,
                  decoration: const InputDecoration(labelText: 'Name (optional)', hintText: 'Walk-in customer'),
                ),
              const SizedBox(height: 12),
              TextFormField(
                key: _tinKey,
                controller: _customerTin,
                textCapitalization: TextCapitalization.characters,
                decoration: InputDecoration(labelText: widget.reverse ? 'Seller KRA PIN (optional)' : 'Customer KRA PIN (optional)'),
                validator: (v) {
                  final s = (v ?? '').trim().toUpperCase();
                  return s.isEmpty || RegExp(r'^[A-Z]\d{9}[A-Z]$').hasMatch(s) ? null : 'A KRA PIN is a letter, 9 digits and a letter';
                },
              ),
              if (widget.reverse) ...[
                const SizedBox(height: 12),
                TextField(
                  controller: _sellerInvoice,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: 'Seller\'s receipt or delivery no. (optional)'),
                ),
              ],
            ]),
          ),
          const SizedBox(height: 24),
          SectionCard(
            title: 'Items',
            padding: const EdgeInsets.fromLTRB(16, 16, 16, 8),
            trailing: Row(mainAxisSize: MainAxisSize.min, children: [
              IconButton(
                tooltip: 'Pick several items',
                onPressed: _pickMany,
                icon: const Icon(Icons.playlist_add_rounded),
              ),
              TextButton.icon(onPressed: _editLine, icon: const Icon(Icons.add_rounded), label: const Text('Add item')),
            ]),
            child: _lines.isEmpty
                ? InkWell(
                    onTap: _editLine,
                    borderRadius: BorderRadius.circular(12),
                    child: const Padding(
                      padding: EdgeInsets.symmetric(vertical: 22),
                      child: Column(children: [
                        CircleIcon(Icons.add_rounded, size: 52, dark: true),
                        SizedBox(height: 10),
                        Text('Add the first item', style: TextStyle(fontWeight: FontWeight.w500)),
                        SizedBox(height: 2),
                        Text('or pick several at once with the list icon', style: TextStyle(color: AppColors.muted, fontSize: 12.5)),
                      ]),
                    ),
                  )
                : Column(children: [
                    for (var i = 0; i < _lines.length; i++)
                      Dismissible(
                        key: ObjectKey(_lines[i]),
                        direction: DismissDirection.endToStart,
                        background: Container(
                          alignment: Alignment.centerRight,
                          padding: const EdgeInsets.only(right: 16),
                          decoration: BoxDecoration(color: AppColors.error, borderRadius: BorderRadius.circular(14)),
                          child: const Icon(Icons.delete_outline, color: Colors.white),
                        ),
                        onDismissed: (_) => setState(() => _lines.removeAt(i)),
                        child: ListTile(
                          contentPadding: EdgeInsets.zero,
                          onTap: () => _editLine(i),
                          leading: CircleAvatar(
                            radius: 18,
                            backgroundColor: Colors.white,
                            child: Text('${i + 1}', style: const TextStyle(color: AppColors.ink, fontWeight: FontWeight.w600, fontSize: 13)),
                          ),
                          title: Text(_lines[i].name, style: const TextStyle(fontWeight: FontWeight.w600)),
                          subtitle: Text('${qty(_lines[i].quantity)} ${_lines[i].unit} × ${amount(_lines[i].price)} · '
                              '${taxTypes[_lines[i].taxType]!.$1}'),
                          trailing: Text(amount(_lines[i].totalCents / 100), style: const TextStyle(fontWeight: FontWeight.w600)),
                        ),
                      ),
                    const Text('Tap an item to edit it, swipe left to remove it.',
                        style: TextStyle(color: AppColors.muted, fontSize: 12)),
                  ]),
          ),
          const SizedBox(height: 24),
          SectionCard(
            title: 'Payment',
            child: Wrap(spacing: 8, runSpacing: 8, children: [
              for (final p in paymentTypes.entries)
                ChoiceChip(
                  label: Text(p.value),
                  selected: _payment == p.key,
                  showCheckmark: false,
                  labelStyle: TextStyle(color: _payment == p.key ? Colors.white : AppColors.ink),
                  onSelected: (_) => setState(() => _payment = p.key),
                ),
            ]),
          ),
          const SizedBox(height: 24),
          SectionCard(
            child: Column(children: [
              InfoRow('Subtotal', money(_net / 100)),
              InfoRow('VAT', money(_tax / 100)),
              const Divider(height: 16),
              InfoRow('Total', money((_net + _tax) / 100), bold: true),
            ]),
          ),
          const SizedBox(height: 90),
        ]),
        bottomNavigationBar: SafeArea(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(20, 8, 20, 10),
            child: FilledButton(
              onPressed: _busy ? null : _submit,
              child: _busy
                  ? const Row(mainAxisAlignment: MainAxisAlignment.center, children: [
                      SizedBox(width: 20, height: 20, child: CircularProgressIndicator(strokeWidth: 2.5, color: Colors.white)),
                      SizedBox(width: 12),
                      Text('Sending to KRA…'),
                    ])
                  : Text(() {
                      final label = widget.reverse ? 'Issue reverse invoice' : 'Issue invoice';
                      return _lines.isEmpty ? label : '$label · ${money((_net + _tax) / 100)}';
                    }()),
            ),
          ),
        ),
      ),
    );
  }
}

/// Adds or edits one line, with item search in the catalogue.
class _LineSheet extends ConsumerStatefulWidget {
  const _LineSheet({this.initial});
  final Line? initial;

  @override
  ConsumerState<_LineSheet> createState() => _LineSheetState();
}

class _LineSheetState extends ConsumerState<_LineSheet> {
  final _form = GlobalKey<FormState>();
  late final _name = TextEditingController(text: widget.initial?.name);
  late final _qty = TextEditingController(text: widget.initial == null ? '1' : qty(widget.initial!.quantity));
  late final _price = TextEditingController(text: widget.initial?.price.toStringAsFixed(2));
  late String _tax = widget.initial?.taxType ?? defaultTaxType;
  late String _unit = widget.initial?.unit ?? 'PCS';
  late String _code = widget.initial?.code ?? '';
  List<CatalogueItem> _suggestions = [];
  Timer? _debounce;

  @override
  void dispose() {
    _debounce?.cancel();
    _name.dispose();
    _qty.dispose();
    _price.dispose();
    super.dispose();
  }

  void _search(String q) {
    _code = '';
    _debounce?.cancel();
    if (q.trim().length < 2) {
      setState(() => _suggestions = []);
      return;
    }
    _debounce = Timer(const Duration(milliseconds: 300), () async {
      try {
        final r = await ref.read(repoProvider).items(q.trim());
        if (mounted && _name.text.trim() == q.trim()) setState(() => _suggestions = r.take(5).toList());
      } catch (_) {
        // Suggestions are a convenience; typing the item works without them.
      }
    });
  }

  void _pick(CatalogueItem it) {
    setState(() {
      _name.text = it.name;
      _code = it.code;
      if (taxTypes.containsKey(it.taxType)) _tax = it.taxType;
      if (units.contains(it.unit)) _unit = it.unit;
      if (it.price != null) _price.text = it.price!.toStringAsFixed(2);
      _suggestions = [];
    });
  }

  @override
  Widget build(BuildContext context) {
    final decimal = [FilteringTextInputFormatter.allow(RegExp(r'^\d*\.?\d{0,3}'))];
    return Padding(
      padding: EdgeInsets.fromLTRB(20, 0, 20, MediaQuery.viewInsetsOf(context).bottom + 20),
      child: Form(
        key: _form,
        child: SingleChildScrollView(
          child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
            SheetTitle(widget.initial == null ? 'Add item' : 'Edit item', subtitle: 'Prices are before VAT.'),
            TextFormField(
              controller: _name,
              autofocus: widget.initial == null,
              textCapitalization: TextCapitalization.sentences,
              onChanged: _search,
              decoration: const InputDecoration(labelText: 'Item', hintText: 'Name or search the catalogue'),
              validator: (v) => (v ?? '').trim().isEmpty ? 'Enter the item name' : null,
            ),
            for (final s in _suggestions)
              ListTile(
                dense: true,
                leading: const Icon(Icons.inventory_2_outlined),
                title: Text(s.name),
                subtitle: Text([s.code, if (s.price != null) money(s.price), taxTypes[s.taxType]?.$1 ?? ''].join(' · ')),
                onTap: () => _pick(s),
              ),
            const SizedBox(height: 12),
            Row(children: [
              Expanded(
                child: TextFormField(
                  controller: _qty,
                  keyboardType: const TextInputType.numberWithOptions(decimal: true),
                  inputFormatters: decimal,
                  decoration: const InputDecoration(labelText: 'Quantity'),
                  validator: (v) => (double.tryParse(v ?? '') ?? 0) > 0 ? null : 'More than 0',
                ),
              ),
              const SizedBox(width: 12),
              Expanded(
                child: DropdownButtonFormField<String>(
                  initialValue: _unit,
                  decoration: const InputDecoration(labelText: 'Unit'),
                  items: [for (final u in units) DropdownMenuItem(value: u, child: Text(u))],
                  onChanged: (v) => setState(() => _unit = v!),
                ),
              ),
            ]),
            const SizedBox(height: 12),
            TextFormField(
              controller: _price,
              keyboardType: const TextInputType.numberWithOptions(decimal: true),
              inputFormatters: [FilteringTextInputFormatter.allow(RegExp(r'^\d*\.?\d{0,2}'))],
              decoration: const InputDecoration(labelText: 'Unit price before VAT', prefixText: 'KES '),
              validator: (v) => (double.tryParse(v ?? '') ?? 0) > 0 ? null : 'Enter a price',
            ),
            const SizedBox(height: 12),
            DropdownButtonFormField<String>(
              initialValue: _tax,
              decoration: const InputDecoration(labelText: 'Tax type'),
              items: [for (final t in taxTypes.entries) DropdownMenuItem(value: t.key, child: Text('${t.key} · ${t.value.$1}'))],
              onChanged: (v) => setState(() => _tax = v!),
            ),
            const SizedBox(height: 20),
            FilledButton(
              onPressed: () {
                if (!_form.currentState!.validate()) return;
                Navigator.pop(
                  context,
                  Line(
                    name: _name.text.trim(),
                    code: _code,
                    quantity: double.parse(_qty.text),
                    price: double.parse(_price.text),
                    taxType: _tax,
                    unit: _unit,
                  ),
                );
              },
              child: Text(widget.initial == null ? 'Add to invoice' : 'Save'),
            ),
          ]),
        ),
      ),
    );
  }
}

/// Your catalogue with a quantity stepper on each item: tick off a whole
/// order, then add everything in one go.
class _PickItemsSheet extends ConsumerStatefulWidget {
  const _PickItemsSheet();

  @override
  ConsumerState<_PickItemsSheet> createState() => _PickItemsSheetState();
}

class _PickItemsSheetState extends ConsumerState<_PickItemsSheet> {
  final _search = TextEditingController();
  List<CatalogueItem>? _items;
  String? _error;
  final Map<String, (CatalogueItem, double)> _qty = {};

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _search.dispose();
    super.dispose();
  }

  Future<void> _load([String q = '']) async {
    try {
      final r = await ref.read(repoProvider).items(q.trim());
      if (mounted && _search.text.trim() == q.trim()) {
        setState(() {
          _items = r;
          _error = null;
        });
      }
    } catch (e) {
      if (mounted) setState(() => _error = ApiException.from(e).message);
    }
  }

  void _step(CatalogueItem it, double by) => setState(() {
        final q = ((_qty[it.code]?.$2 ?? 0) + by).clamp(0, 99999).toDouble();
        q == 0 ? _qty.remove(it.code) : _qty[it.code] = (it, q);
      });

  int get _totalCents => _qty.values.fold(0, (s, e) => s + _line(e.$1, e.$2).totalCents);

  Line _line(CatalogueItem it, double q) => Line(
        name: it.name,
        code: it.code,
        quantity: q,
        price: it.price ?? 0,
        taxType: taxTypes.containsKey(it.taxType) ? it.taxType : defaultTaxType,
        unit: it.unit.isEmpty ? 'PCS' : it.unit,
      );

  @override
  Widget build(BuildContext context) {
    final items = _items;
    return SizedBox(
      height: MediaQuery.of(context).size.height * 0.85,
      child: Column(children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(20, 0, 20, 8),
          child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
            const SheetTitle('Pick items', subtitle: 'Set a quantity on each item you sold, then add them all.'),
            TextField(
              controller: _search,
              decoration: const InputDecoration(prefixIcon: Icon(Icons.search_rounded), hintText: 'Search name or code'),
              onChanged: _load,
            ),
          ]),
        ),
        Expanded(
          child: _error != null
              ? Center(child: Text(_error!, style: const TextStyle(color: AppColors.error)))
              : items == null
                  ? const Center(child: CircularProgressIndicator())
                  : items.isEmpty
                      ? const Center(
                          child: Padding(
                            padding: EdgeInsets.all(24),
                            child: Text('No items found. Add your catalogue under More → Import items.',
                                textAlign: TextAlign.center, style: TextStyle(color: AppColors.muted)),
                          ),
                        )
                      : ListView.separated(
                          padding: const EdgeInsets.symmetric(horizontal: 20),
                          itemCount: items.length,
                          separatorBuilder: (_, _) => const Divider(height: 1),
                          itemBuilder: (_, i) {
                            final it = items[i];
                            final q = _qty[it.code]?.$2 ?? 0;
                            return Padding(
                              padding: const EdgeInsets.symmetric(vertical: 6),
                              child: Row(children: [
                                Expanded(
                                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                                    Text(it.name, style: const TextStyle(fontWeight: FontWeight.w600, fontSize: 15)),
                                    Text('${it.code} · ${it.price == null ? 'no price' : amount(it.price)} · ${taxTypes[it.taxType]?.$1 ?? it.taxType}',
                                        style: const TextStyle(color: AppColors.muted, fontSize: 12.5)),
                                  ]),
                                ),
                                if (q > 0)
                                  IconButton(
                                    tooltip: 'Fewer',
                                    onPressed: () => _step(it, -1),
                                    icon: const Icon(Icons.remove_circle_outline_rounded),
                                  ),
                                if (q > 0)
                                  SizedBox(
                                    width: 32,
                                    child: Text(qty(q), textAlign: TextAlign.center, style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w700)),
                                  ),
                                IconButton(
                                  tooltip: 'More',
                                  onPressed: () => _step(it, 1),
                                  icon: Icon(q > 0 ? Icons.add_circle_rounded : Icons.add_circle_outline_rounded),
                                ),
                              ]),
                            );
                          },
                        ),
        ),
        SafeArea(
          top: false,
          child: Padding(
            padding: const EdgeInsets.fromLTRB(20, 8, 20, 10),
            child: FilledButton(
              onPressed: _qty.isEmpty ? null : () => Navigator.pop(context, [for (final e in _qty.values) _line(e.$1, e.$2)]),
              child: Text(_qty.isEmpty
                  ? 'Choose items'
                  : 'Add ${_qty.length} ${_qty.length == 1 ? 'item' : 'items'} · ${money(_totalCents / 100)}'),
            ),
          ),
        ),
      ]),
    );
  }
}
