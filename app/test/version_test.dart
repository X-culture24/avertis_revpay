import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:revpay_connect/core/config.dart';

void main() {
  test('appVersion matches pubspec.yaml', () {
    final m = RegExp(r'^version:\s*([0-9.]+)', multiLine: true).firstMatch(File('pubspec.yaml').readAsStringSync());
    expect(appVersion, m!.group(1));
  });
}
