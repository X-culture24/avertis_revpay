import 'package:flutter_test/flutter_test.dart';
import 'package:revpay_connect/features/auth/register_screen.dart';

void main() {
  test('Kenyan mobile numbers are normalised to +254', () {
    expect(normalizeKenyanPhone('0712 345 678'), '+254712345678');
    expect(normalizeKenyanPhone('0110345678'), '+254110345678');
    expect(normalizeKenyanPhone('+254712345678'), '+254712345678');
    expect(normalizeKenyanPhone('254712345678'), '+254712345678');
    expect(normalizeKenyanPhone('712345678'), '+254712345678');
    expect(normalizeKenyanPhone('0212345678'), isNull);
    expect(normalizeKenyanPhone('07123'), isNull);
  });

  test('KRA PIN format', () {
    expect(validKraPin('P051234567X'), isTrue);
    expect(validKraPin('p051234567x'), isTrue);
    expect(validKraPin('P05123456X'), isFalse);
    expect(validKraPin('051234567XX'), isFalse);
  });

  test('password strength', () {
    expect(passwordStrength(''), 0);
    expect(passwordStrength('abc'), 1);
    expect(passwordStrength('abcdefgh'), 1);
    expect(passwordStrength('Abcdefgh'), 2);
    expect(passwordStrength('Abcdefgh1!xyz'), 4);
  });
}
