import 'package:flutter/material.dart';

import '../core/theme.dart';

/// The app mark: an "R" in a rounded square.
class AppLogo extends StatelessWidget {
  const AppLogo({super.key, this.size = 56, this.inverse = false});
  final double size;
  final bool inverse;

  @override
  Widget build(BuildContext context) => Container(
        width: size,
        height: size,
        alignment: Alignment.center,
        decoration: BoxDecoration(color: inverse ? Colors.white : AppColors.ink, borderRadius: BorderRadius.circular(size * 0.28)),
        child: Text('R',
            style: TextStyle(color: inverse ? AppColors.ink : Colors.white, fontSize: size * 0.5, fontWeight: FontWeight.w800)),
      );
}
