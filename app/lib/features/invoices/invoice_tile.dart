import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';

import '../../core/format.dart';
import '../../core/theme.dart';
import '../../models/models.dart';
import '../../widgets/common.dart';

/// An invoice as a statement line: icon, customer, number and time, amount.
class InvoiceTile extends StatelessWidget {
  const InvoiceTile(this.invoice, {super.key, this.showDay = true, this.padding = const EdgeInsets.symmetric(horizontal: 20, vertical: 10)});
  final Invoice invoice;
  final bool showDay;
  final EdgeInsets padding;

  @override
  Widget build(BuildContext context) {
    final inv = invoice;
    final when = inv.createdAt;
    final time = when == null ? '' : DateFormat('HH:mm').format(when);
    final icon = switch (inv.status) {
      InvoiceStatus.confirmed when inv.isCreditNote => Icons.undo_rounded,
      InvoiceStatus.confirmed when inv.isReverse => Icons.south_west_rounded,
      InvoiceStatus.confirmed => Icons.north_east_rounded,
      InvoiceStatus.failed => Icons.priority_high_rounded,
      InvoiceStatus.retry => Icons.sync_rounded,
      _ => Icons.schedule_rounded,
    };
    return InkWell(
      onTap: () => context.push('/invoices/${inv.id}'),
      child: Padding(
        padding: padding,
        child: Row(children: [
          CircleIcon(icon, size: 44, color: inv.status == InvoiceStatus.confirmed ? null : AppColors.status(inv.status)),
          const SizedBox(width: 14),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(inv.customerLabel, maxLines: 1, overflow: TextOverflow.ellipsis, style: const TextStyle(fontWeight: FontWeight.w600, fontSize: 15)),
              const SizedBox(height: 3),
              Text('${inv.isCreditNote ? 'Credit note ' : inv.isReverse ? 'Reverse ' : ''}${inv.shortNumber} · ${showDay ? '${dayLabel(when)}, ' : ''}$time',
                  maxLines: 1, overflow: TextOverflow.ellipsis, style: const TextStyle(color: AppColors.muted, fontSize: 12.5)),
            ]),
          ),
          const SizedBox(width: 8),
          Column(crossAxisAlignment: CrossAxisAlignment.end, children: [
            Text(money(inv.isCreditNote ? -inv.total : inv.total, currency: inv.currency), style: const TextStyle(fontWeight: FontWeight.w700, fontSize: 15)),
            const SizedBox(height: 4),
            StatusChip(inv.status),
          ]),
        ]),
      ),
    );
  }
}
