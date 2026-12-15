import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api.dart';
import '../../core/format.dart';
import '../../core/providers.dart';
import '../../core/theme.dart';
import '../../models/models.dart';
import '../../widgets/common.dart';
import '../../widgets/result_screen.dart';

enum ImportKind { invoices, items }

/// Upload many invoices (or items) at once from a CSV or Excel file:
/// download the template, choose the file, check the preview, then issue.
class ImportScreen extends ConsumerStatefulWidget {
  const ImportScreen({super.key, required this.kind, this.preview, this.fileName = ''});
  final ImportKind kind;

  /// A preview to show straight away (screenshots).
  final Json? preview;
  final String fileName;

  @override
  ConsumerState<ImportScreen> createState() => _ImportScreenState();
}

class _ImportScreenState extends ConsumerState<ImportScreen> {
  List<int>? _bytes;
  String _name = '';
  Json? _preview;
  bool _busy = false;
  bool _done = false;

  @override
  void initState() {
    super.initState();
    if (widget.preview != null) {
      _preview = widget.preview;
      _name = widget.fileName;
      _bytes = const [];
    }
  }

  bool get _invoices => widget.kind == ImportKind.invoices;
  String get _noun => _invoices ? 'invoices' : 'items';

  Future<void> _template(String ext) => runAction(context, () async {
        final file = await ref.read(repoProvider).template('$_noun.$ext');
        if (mounted) await shareFile(context, file, text: 'Revpay $_noun template');
        return null;
      });

  Future<Json> _send({required bool dryRun}) {
    final repo = ref.read(repoProvider);
    return _invoices
        ? repo.importInvoices(_bytes!, _name, dryRun: dryRun)
        : repo.importItems(_bytes!, _name, dryRun: dryRun);
  }

  Future<void> _pick() async {
    final f = await FilePicker.pickFile(type: FileType.custom, allowedExtensions: const ['csv', 'xlsx']);
    if (f == null) return;
    final bytes = await f.readAsBytes();
    if (bytes.length > 10 * 1024 * 1024) {
      if (mounted) toast(context, 'The file is larger than 10 MB. Split it into smaller files.', error: true);
      return;
    }
    setState(() {
      _bytes = bytes;
      _name = f.name;
      _preview = null;
      _busy = true;
    });
    try {
      final p = await _send(dryRun: true);
      if (mounted) setState(() => _preview = p);
    } catch (e) {
      if (mounted) toast(context, ApiException.from(e).message, error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  int _n(String k) => ((_preview?[k] as num?) ?? 0).toInt();
  int get _ready => _invoices ? _n('ready') : _n('valid');

  Future<void> _commit() async {
    final p = _preview!;
    final sandbox = ref.read(sessionProvider).value?.company?.sandbox ?? false;
    final ok = await confirm(
      context,
      title: _invoices ? 'Issue $_ready invoices?' : 'Save $_ready items?',
      message: _invoices
          ? 'They are sent to KRA in the background and cannot be edited. Rows with errors and invoices already issued are skipped.'
              '${sandbox ? '\n\nSandbox: these are tests sent to KRA\'s sandbox.' : ''}'
          : 'Items with a code you already have are updated; the rest are added.',
      action: _invoices ? 'Issue' : 'Save',
      details: [
        ('File', _name),
        if (_invoices) ('Invoices', '$_ready'),
        if (_invoices) ('Total', money(toDouble(p['total']))),
        if (!_invoices) ('Items', '$_ready'),
        if (_n('duplicates') > 0) ('Already issued', '${_n('duplicates')} (skipped)'),
        if (_n('errors') > 0 || (p['row_errors'] as List? ?? const []).isNotEmpty)
          ('With errors', '${_invoices ? _n('errors') : (p['row_errors'] as List).length} (skipped)'),
      ],
    );
    if (!ok || !mounted) return;
    setState(() => _busy = true);
    try {
      final r = await _send(dryRun: false);
      ref.invalidate(dashboardProvider);
      ref.invalidate(recentInvoicesProvider);
      if (!mounted) return;
      _done = true;
      final issued = ((r[_invoices ? 'issued' : 'added'] as num?) ?? 0).toInt();
      final updated = ((r['updated'] as num?) ?? 0).toInt();
      showResult(
        context,
        ResultArgs(
          kind: issued + updated > 0 ? ResultKind.success : ResultKind.failed,
          title: _invoices ? '$issued invoices issued' : '${issued + updated} items saved',
          message: _invoices
              ? 'They are on their way to KRA. Follow each one in Invoices; Revpay retries automatically if KRA does not answer.'
              : 'They now appear when you add items to an invoice.',
          details: [
            ('File', _name),
            if (_invoices) ('Total', money(toDouble(r['total']))),
            if (!_invoices) ('Added', '$issued'),
            if (!_invoices) ('Updated', '$updated'),
            if (_invoices && _n('duplicates') > 0) ('Skipped, already issued', '${_n('duplicates')}'),
          ],
          primaryLabel: _invoices ? 'View invoices' : null,
          primaryLocation: _invoices ? '/invoices' : null,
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
    final p = _preview;
    return PopScope(
      canPop: _done || p == null || _busy,
      onPopInvokedWithResult: (didPop, _) async {
        if (didPop) return;
        final nav = Navigator.of(context);
        if (await confirm(context, title: 'Leave without importing?', message: 'Nothing from this file has been saved.', action: 'Leave', destructive: true)) {
          _done = true;
          if (nav.mounted) nav.pop();
        }
      },
      child: Scaffold(
        appBar: AppBar(title: Text(_invoices ? 'Import invoices' : 'Import items')),
        body: ListView(padding: const EdgeInsets.fromLTRB(20, 8, 20, 24), children: [
          Text.rich(
            TextSpan(children: [
              TextSpan(text: _invoices ? 'Many invoices, ' : 'Your whole catalogue, ', style: const TextStyle(fontWeight: FontWeight.w300)),
              const TextSpan(text: 'one file', style: TextStyle(fontWeight: FontWeight.w700)),
            ]),
            style: const TextStyle(fontFamily: font, fontSize: 30, height: 1.15, color: AppColors.ink),
          ),
          const SizedBox(height: 8),
          Text(
            _invoices
                ? 'One row per item. Rows with the same reference become one invoice. A reference is never issued twice, so uploading the same file again is safe.'
                : 'One row per item: code, name, price before VAT, tax type (A–E), unit and category. Items with a code you already have are updated.',
            style: const TextStyle(color: AppColors.muted, fontSize: 15, height: 1.4),
          ),
          const SizedBox(height: 20),
          SectionCard(
            title: '1 · Get the template',
            child: Row(children: [
              Expanded(child: OutlinedButton.icon(onPressed: () => _template('xlsx'), icon: const Icon(Icons.grid_on_rounded, size: 18), label: const Text('Excel'))),
              const SizedBox(width: 10),
              Expanded(child: OutlinedButton.icon(onPressed: () => _template('csv'), icon: const Icon(Icons.description_outlined, size: 18), label: const Text('CSV'))),
            ]),
          ),
          const SizedBox(height: 18),
          SectionCard(
            title: '2 · Choose your file',
            child: InkWell(
              onTap: _busy ? null : _pick,
              borderRadius: BorderRadius.circular(14),
              child: Padding(
                padding: const EdgeInsets.symmetric(vertical: 14),
                child: Row(children: [
                  CircleIcon(_bytes == null ? Icons.upload_file_rounded : Icons.task_rounded, dark: true),
                  const SizedBox(width: 14),
                  Expanded(
                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                      Text(_bytes == null ? 'Choose a CSV or Excel file' : _name,
                          style: const TextStyle(fontWeight: FontWeight.w600, fontSize: 15), overflow: TextOverflow.ellipsis),
                      Text(_bytes == null ? 'Up to 5,000 rows, 10 MB' : 'Tap to choose another file',
                          style: const TextStyle(color: AppColors.muted, fontSize: 12.5)),
                    ]),
                  ),
                  if (_busy) const SizedBox(width: 22, height: 22, child: CircularProgressIndicator(strokeWidth: 2.5)),
                ]),
              ),
            ),
          ),
          if (p != null) ...[
            const SizedBox(height: 18),
            SectionCard(
              title: '3 · Check before issuing',
              child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                Row(children: [
                  _Count(_invoices ? 'Ready' : 'Valid', '$_ready', AppColors.success),
                  if (_invoices) _Count('Already issued', '${_n('duplicates')}', AppColors.muted),
                  _Count('Errors', '${_invoices ? _n('errors') : (p['row_errors'] as List? ?? const []).length}', AppColors.error),
                ]),
                if (_invoices) ...[
                  const Divider(height: 26),
                  InfoRow('Total to issue', money(toDouble(p['total'])), bold: true),
                  const SizedBox(height: 6),
                  for (final inv in ((p['invoices'] as List?) ?? const []).cast<Map>().take(200)) _InvoiceRow(inv.cast<String, dynamic>()),
                ],
                if ((p['row_errors'] as List? ?? const []).isNotEmpty) ...[
                  const Divider(height: 26),
                  const Text('Rows with errors', style: TextStyle(fontWeight: FontWeight.w700)),
                  const SizedBox(height: 6),
                  for (final e in (p['row_errors'] as List).cast<Map>().take(100))
                    Padding(
                      padding: const EdgeInsets.symmetric(vertical: 3),
                      child: Text('Row ${e['row']}: ${e['message']}', style: const TextStyle(color: AppColors.error, fontSize: 13)),
                    ),
                ],
              ]),
            ),
          ],
        ]),
        bottomNavigationBar: p == null
            ? null
            : SafeArea(
                child: Padding(
                  padding: const EdgeInsets.fromLTRB(20, 8, 20, 10),
                  child: FilledButton(
                    onPressed: _busy || _ready == 0 ? null : _commit,
                    child: Text(_ready == 0
                        ? 'Nothing to ${_invoices ? 'issue' : 'save'}'
                        : _invoices
                            ? 'Issue $_ready invoices · ${money(toDouble(p['total']))}'
                            : 'Save $_ready items'),
                  ),
                ),
              ),
      ),
    );
  }
}

class _Count extends StatelessWidget {
  const _Count(this.label, this.value, this.color);
  final String label, value;
  final Color color;

  @override
  Widget build(BuildContext context) => Expanded(
        child: Column(children: [
          Text(value, style: TextStyle(fontSize: 24, fontWeight: FontWeight.w700, color: color == AppColors.muted ? AppColors.ink : color)),
          Text(label, style: const TextStyle(color: AppColors.muted, fontSize: 12.5)),
        ]),
      );
}

class _InvoiceRow extends StatelessWidget {
  const _InvoiceRow(this.j);
  final Json j;

  @override
  Widget build(BuildContext context) {
    final status = '${j['status']}';
    final (icon, color) = switch (status) {
      'ready' => (Icons.check_circle_rounded, AppColors.success),
      'duplicate' => (Icons.remove_circle_outline_rounded, AppColors.muted),
      _ => (Icons.error_rounded, AppColors.error),
    };
    final err = '${j['error'] ?? ''}';
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 6),
      child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
        Icon(icon, color: color, size: 20),
        const SizedBox(width: 10),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Text('${j['reference']} · ${j['customer']}', style: const TextStyle(fontWeight: FontWeight.w600)),
            Text(err.isNotEmpty ? err : '${j['items']} items', style: TextStyle(color: err.isNotEmpty ? color : AppColors.muted, fontSize: 12.5)),
          ]),
        ),
        Text(amount(toDouble(j['total'])), style: const TextStyle(fontWeight: FontWeight.w600)),
      ]),
    );
  }
}
