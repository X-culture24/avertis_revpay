import 'package:intl/intl.dart';

final _money = NumberFormat('#,##0.00', 'en_US');
final _compact = NumberFormat.compact(locale: 'en_US');

String money(num? v, {String currency = 'KES'}) =>
    (v ?? 0) < 0 ? '−$currency ${_money.format(-(v!))}' : '$currency ${_money.format(v ?? 0)}';
String amount(num? v) => _money.format(v ?? 0);
String compact(num? v) => _compact.format(v ?? 0);

String qty(num v) => v == v.roundToDouble() ? v.toInt().toString() : v.toString();

DateTime? parseDate(Object? v) => v is String && v.isNotEmpty ? DateTime.tryParse(v)?.toLocal() : null;

String dateTime(DateTime? d) => d == null ? '—' : DateFormat('d MMM yyyy, HH:mm').format(d);
String dateOnly(DateTime? d) => d == null ? '—' : DateFormat('d MMM yyyy').format(d);
String apiDay(DateTime d) => DateFormat('yyyy-MM-dd').format(d);

/// "just now", "5 min ago", "3 h ago", then the date.
String ago(DateTime? d) {
  if (d == null) return 'never';
  final diff = DateTime.now().difference(d);
  if (diff.inSeconds < 60) return 'just now';
  if (diff.inMinutes < 60) return '${diff.inMinutes} min ago';
  if (diff.inHours < 24) return '${diff.inHours} h ago';
  if (diff.inDays < 7) return '${diff.inDays} d ago';
  return dateOnly(d);
}

double toDouble(Object? v) => v is num ? v.toDouble() : double.tryParse('$v') ?? 0;
