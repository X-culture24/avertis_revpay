import 'package:flutter_test/flutter_test.dart';
import 'package:revpay_connect/features/invoices/create_invoice_screen.dart';
import 'package:revpay_connect/models/models.dart';

void main() {
  test('line totals match the server (same case as the Go test)', () {
    final lines = [
      Line(name: 'Sugar', quantity: 2, price: 150, taxType: 'B'), // 16%
      Line(name: 'Milk', quantity: 3, price: 55.50, taxType: 'E'), // 8%
      Line(name: 'Bread', quantity: 1.5, price: 60, taxType: 'C'), // 0%
      Line(name: 'Maize', quantity: 1, price: 100, taxType: 'A'), // exempt
    ];
    final net = lines.fold<int>(0, (s, l) => s + l.netCents);
    final tax = lines.fold<int>(0, (s, l) => s + l.taxCents);
    expect(tax, 6132);
    expect(net + tax, 71782);
  });

  test('awkward decimals round per line', () {
    final l = Line(name: 'x', quantity: 0.333, price: 19.99, taxType: 'B');
    expect(l.netCents, 666); // 6.65667 -> 6.66
    expect(l.taxCents, 107); // 1.0656 -> 1.07
    expect(l.toJson()['unit_price'], '19.99');
  });

  test('KRA codes: tax types, payment methods, credit note reasons', () {
    expect(taxTypes.map((k, v) => MapEntry(k, v.$2)), {'A': 0, 'B': 16, 'C': 0, 'D': 0, 'E': 8});
    expect(Line(name: 'x', quantity: 1, price: 1).taxType, 'B');
    expect(refundReasons.keys.toSet(), {'01', '02', '03', '04', '05', '06'});
    expect(paymentLabel('CASH_CREDIT'), 'Cash and credit');
    expect(refundReasonLabel('09'), 'Wrong amount or price'); // shown for old credit notes
  });
}
