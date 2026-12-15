import 'package:flutter/material.dart';

import '../core/theme.dart';

/// The app mark (logo 3, the green "rp") on a white rounded tile, so it
/// reads on black heroes and white screens alike.
class AppLogo extends StatelessWidget {
  const AppLogo({super.key, this.size = 56, this.inverse = false});
  final double size;

  /// Kept for callers on dark backgrounds; the tile is white either way.
  final bool inverse;

  @override
  Widget build(BuildContext context) => Container(
        width: size,
        height: size,
        padding: EdgeInsets.all(size * 0.16),
        decoration: BoxDecoration(
          color: Colors.white,
          borderRadius: BorderRadius.circular(size * 0.28),
          border: inverse ? null : Border.all(color: AppColors.border),
        ),
        child: Image.asset('assets/brand/logo-mark.png', fit: BoxFit.contain, semanticLabel: 'Revpay'),
      );
}

/// The full logo: mark and "RevPay" wordmark, in its own greens.
class AppLogoFull extends StatelessWidget {
  const AppLogoFull({super.key, this.width = 220});
  final double width;

  @override
  Widget build(BuildContext context) =>
      Image.asset('assets/brand/logo-full.png', width: width, fit: BoxFit.contain, semanticLabel: 'RevPay');
}
