import 'package:flutter/material.dart';

import '../models/models.dart';

/// Black and white, set in Lexend. Screens are a light grey, content sits on
/// white cards, and hero cards are black. Status colours are used only for
/// small signals (chips, icons), never for large areas.
abstract final class AppColors {
  static const ink = Color(0xFF0A0A0A); // text and primary actions
  static const brand = Color(0xFF0A0A0A); // hero cards, splash
  static const brand2 = Color(0xFF262626); // lighter end of the hero gradient
  static const ink2 = Color(0x24FFFFFF); // raised chip on the black hero
  static const muted = Color(0xFF737373);
  static const faint = Color(0xFFBDBDBD);
  static const border = Color(0xFFE6E6E6);
  static const background = Color(0xFFF5F5F5); // screen background
  static const surface = Color(0xFFF2F2F2); // soft fills inside white cards
  static const accent = ink;
  static const success = Color(0xFF1E9E55);
  static const warning = Color(0xFFE08A00);
  static const error = Color(0xFFD93025);

  static Color status(InvoiceStatus s) => switch (s) {
        InvoiceStatus.confirmed => success,
        InvoiceStatus.failed => error,
        InvoiceStatus.retry => warning,
        _ => muted,
      };
}

const font = 'Lexend';

/// The navy gradient behind hero cards and headers.
const heroGradient = LinearGradient(
  begin: Alignment.topLeft,
  end: Alignment.bottomRight,
  colors: [AppColors.brand, AppColors.brand2],
);

BoxDecoration heroDecoration({double radius = 24}) =>
    BoxDecoration(gradient: heroGradient, borderRadius: BorderRadius.circular(radius), boxShadow: const [
      BoxShadow(color: Color(0x26000000), blurRadius: 18, offset: Offset(0, 8)),
    ]);

/// A white card with a hairline border, as used for every content block.
BoxDecoration cardDecoration({double radius = 18}) => BoxDecoration(
      color: Colors.white,
      borderRadius: BorderRadius.circular(radius),
      border: Border.all(color: AppColors.border),
    );

ThemeData buildTheme() {
  final scheme = ColorScheme.fromSeed(seedColor: AppColors.brand).copyWith(
    primary: AppColors.brand,
    onPrimary: Colors.white,
    secondary: AppColors.ink,
    onSecondary: Colors.white,
    error: AppColors.error,
    surface: Colors.white,
    onSurface: AppColors.ink,
    onSurfaceVariant: AppColors.muted,
    surfaceContainerLowest: Colors.white,
    surfaceContainerLow: Colors.white,
    surfaceContainer: Colors.white,
    surfaceContainerHigh: Colors.white,
    surfaceContainerHighest: AppColors.surface,
    outline: AppColors.faint,
    outlineVariant: AppColors.border,
    surfaceTint: Colors.transparent,
  );
  final base = ThemeData(useMaterial3: true, colorScheme: scheme, fontFamily: font, scaffoldBackgroundColor: AppColors.background);
  final text = base.textTheme.apply(bodyColor: AppColors.ink, displayColor: AppColors.ink, fontFamily: font);
  final pill = RoundedRectangleBorder(borderRadius: BorderRadius.circular(14));
  final field = OutlineInputBorder(borderRadius: BorderRadius.circular(14), borderSide: const BorderSide(color: AppColors.border));

  return base.copyWith(
    textTheme: text,
    appBarTheme: const AppBarTheme(
      backgroundColor: AppColors.background,
      foregroundColor: AppColors.ink,
      elevation: 0,
      scrolledUnderElevation: 0,
      centerTitle: true,
      titleTextStyle: TextStyle(fontFamily: font, fontSize: 18, fontWeight: FontWeight.w600, color: AppColors.ink),
    ),
    cardTheme: CardThemeData(
      color: Colors.white,
      elevation: 0,
      margin: EdgeInsets.zero,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(18), side: const BorderSide(color: AppColors.border)),
    ),
    inputDecorationTheme: InputDecorationTheme(
      filled: true,
      fillColor: Colors.white,
      contentPadding: const EdgeInsets.symmetric(horizontal: 18, vertical: 16),
      border: field,
      enabledBorder: field,
      focusedBorder: field.copyWith(borderSide: const BorderSide(color: AppColors.ink, width: 1.6)),
      errorBorder: field.copyWith(borderSide: const BorderSide(color: AppColors.error)),
      focusedErrorBorder: field.copyWith(borderSide: const BorderSide(color: AppColors.error, width: 1.4)),
      labelStyle: const TextStyle(color: AppColors.muted),
      floatingLabelStyle: const TextStyle(color: AppColors.ink, fontWeight: FontWeight.w500),
      hintStyle: const TextStyle(color: AppColors.faint),
    ),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(
        backgroundColor: AppColors.ink,
        foregroundColor: Colors.white,
        disabledBackgroundColor: AppColors.faint,
        disabledForegroundColor: Colors.white,
        minimumSize: const Size.fromHeight(54),
        shape: pill,
        textStyle: const TextStyle(fontFamily: font, fontSize: 16, fontWeight: FontWeight.w600),
      ),
    ),
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: OutlinedButton.styleFrom(
        minimumSize: const Size.fromHeight(52),
        foregroundColor: AppColors.brand,
        side: const BorderSide(color: AppColors.brand, width: 1.2),
        shape: pill,
        textStyle: const TextStyle(fontFamily: font, fontSize: 15, fontWeight: FontWeight.w600),
      ),
    ),
    textButtonTheme: TextButtonThemeData(
      style: TextButton.styleFrom(
        foregroundColor: AppColors.ink,
        textStyle: const TextStyle(fontFamily: font, fontWeight: FontWeight.w600),
      ),
    ),
    floatingActionButtonTheme: const FloatingActionButtonThemeData(
      backgroundColor: AppColors.ink,
      foregroundColor: Colors.white,
      elevation: 2,
      shape: CircleBorder(),
    ),
    chipTheme: base.chipTheme.copyWith(
      backgroundColor: Colors.white,
      selectedColor: AppColors.brand,
      side: const BorderSide(color: AppColors.border),
      labelStyle: const TextStyle(fontFamily: font, fontWeight: FontWeight.w500, color: AppColors.ink),
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(30)),
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 6),
    ),
    segmentedButtonTheme: SegmentedButtonThemeData(
      style: SegmentedButton.styleFrom(
        selectedBackgroundColor: AppColors.brand,
        selectedForegroundColor: Colors.white,
        foregroundColor: AppColors.ink,
        side: const BorderSide(color: AppColors.border),
        textStyle: const TextStyle(fontFamily: font, fontWeight: FontWeight.w500),
      ),
    ),
    switchTheme: SwitchThemeData(
      thumbColor: WidgetStateProperty.all(Colors.white),
      trackColor: WidgetStateProperty.resolveWith((s) => s.contains(WidgetState.selected) ? AppColors.ink : AppColors.faint),
      trackOutlineColor: WidgetStateProperty.all(Colors.transparent),
    ),
    progressIndicatorTheme: const ProgressIndicatorThemeData(color: AppColors.ink),
    dividerTheme: const DividerThemeData(color: AppColors.border, space: 1, thickness: 1),
    listTileTheme: const ListTileThemeData(
      iconColor: AppColors.brand,
      titleTextStyle: TextStyle(fontFamily: font, fontSize: 15, fontWeight: FontWeight.w500, color: AppColors.ink),
      subtitleTextStyle: TextStyle(fontFamily: font, fontSize: 13, color: AppColors.muted),
    ),
    bottomSheetTheme: const BottomSheetThemeData(
      backgroundColor: Colors.white,
      surfaceTintColor: Colors.transparent,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.vertical(top: Radius.circular(28))),
    ),
    dialogTheme: DialogThemeData(
      backgroundColor: Colors.white,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(24)),
      titleTextStyle: const TextStyle(fontFamily: font, fontSize: 19, fontWeight: FontWeight.w700, color: AppColors.ink),
    ),
    popupMenuTheme: PopupMenuThemeData(
      color: Colors.white,
      elevation: 6,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(16)),
      textStyle: const TextStyle(fontFamily: font, color: AppColors.ink),
    ),
    snackBarTheme: SnackBarThemeData(
      behavior: SnackBarBehavior.floating,
      backgroundColor: AppColors.brand,
      contentTextStyle: const TextStyle(fontFamily: font, color: Colors.white),
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(14)),
    ),
    datePickerTheme: const DatePickerThemeData(backgroundColor: Colors.white, surfaceTintColor: Colors.transparent),
  );
}
