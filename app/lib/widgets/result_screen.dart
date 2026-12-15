import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';

import '../core/theme.dart';
import 'common.dart';

enum ResultKind { success, pending, failed }

/// What a result screen shows. [primaryLabel] opens [primaryLocation] in
/// place of the result screen, so going back from there also returns to the
/// page before the form.
class ResultArgs {
  const ResultArgs({
    required this.title,
    required this.message,
    this.kind = ResultKind.success,
    this.details = const [],
    this.primaryLabel,
    this.primaryLocation,
  });
  final String title;
  final String message;
  final ResultKind kind;
  final List<(String, String)> details;
  final String? primaryLabel;
  final String? primaryLocation;
}

/// Shows a result screen. With [replace], it takes the place of the current
/// page (a finished form), so back returns to the page before that form.
void showResult(BuildContext context, ResultArgs args, {bool replace = false}) =>
    replace ? context.pushReplacement('/result', extra: args) : context.push('/result', extra: args);

/// A full-page outcome: big icon, title, message, details. The back arrow,
/// the Done button and the system back gesture all return to the previous
/// page.
class ResultScreen extends StatelessWidget {
  const ResultScreen({super.key, required this.args});
  final ResultArgs args;

  void _back(BuildContext context) {
    if (context.canPop()) {
      context.pop();
    } else {
      context.go('/');
    }
  }

  @override
  Widget build(BuildContext context) {
    final (icon, fill, fg) = switch (args.kind) {
      ResultKind.success => (Icons.check_rounded, AppColors.ink, Colors.white),
      ResultKind.pending => (Icons.hourglass_top_rounded, AppColors.surface, AppColors.ink),
      ResultKind.failed => (Icons.priority_high_rounded, AppColors.error.withValues(alpha: 0.12), AppColors.error),
    };
    return Scaffold(
      appBar: AppBar(
        leading: IconButton(tooltip: 'Back', icon: const Icon(Icons.arrow_back_rounded), onPressed: () => _back(context)),
      ),
      body: SafeArea(
        child: ListView(padding: const EdgeInsets.fromLTRB(24, 24, 24, 24), children: [
          Center(
            child: Container(
              width: 104,
              height: 104,
              decoration: BoxDecoration(
                color: fill,
                borderRadius: BorderRadius.circular(32),
                boxShadow: args.kind == ResultKind.success
                    ? const [BoxShadow(color: Color(0x33000000), blurRadius: 24, offset: Offset(0, 10))]
                    : null,
              ),
              child: Icon(icon, color: fg, size: 62),
            ),
          ),
          const SizedBox(height: 26),
          Text(args.title, textAlign: TextAlign.center, style: const TextStyle(fontSize: 26, fontWeight: FontWeight.w700)),
          const SizedBox(height: 8),
          Text(args.message, textAlign: TextAlign.center, style: const TextStyle(color: AppColors.muted, fontSize: 15, height: 1.4)),
          if (args.details.isNotEmpty) ...[
            const SizedBox(height: 26),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
              decoration: cardDecoration(),
              child: Column(children: [for (final (k, v) in args.details) InfoRow(k, v)]),
            ),
          ],
        ]),
      ),
      bottomNavigationBar: SafeArea(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(24, 8, 24, 12),
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            if (args.primaryLabel != null && args.primaryLocation != null) ...[
              FilledButton(
                onPressed: () => context.pushReplacement(args.primaryLocation!),
                child: Text(args.primaryLabel!),
              ),
              const SizedBox(height: 10),
            ],
            args.primaryLabel == null
                ? FilledButton(onPressed: () => _back(context), child: const Text('Done'))
                : OutlinedButton(onPressed: () => _back(context), child: const Text('Done')),
          ]),
        ),
      ),
    );
  }
}
