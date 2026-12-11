import 'package:flutter_test/flutter_test.dart';
import 'package:revpay_connect/features/invoices/create_invoice_screen.dart';

void main() {
  test('line totals match the server (same case as the Go test)', () {
    final lines = [
      Line(name: 'Sugar', quantity: 2, price: 150, taxType: 'A'),
      Line(name: 'Milk', quantity: 3, price: 55.50, taxType: 'B'),
      Line(name: 'Bread', quantity: 1.5, price: 60, taxType: 'C'),
    ];
    final net = lines.fold<int>(0, (s, l) => s + l.netCents);
    final tax = lines.fold<int>(0, (s, l) => s + l.taxCents);
    expect(tax, 6132);
    expect(net + tax, 61782);
  });

  test('awkward decimals round per line', () {
    final l = Line(name: 'x', quantity: 0.333, price: 19.99, taxType: 'A');
    expect(l.netCents, 666); // 6.65667 -> 6.66
    expect(l.taxCents, 107); // 1.0656 -> 1.07
    expect(l.toJson()['unit_price'], '19.99');
  });
}
