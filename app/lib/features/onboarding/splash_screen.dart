import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/theme.dart';
import '../../widgets/logo.dart';

/// How long the splash stays at launch (overridden to zero in tests).
final splashDurationProvider = Provider<Duration>((_) => const Duration(milliseconds: 2400));

/// True once the launch splash has played; the router waits for it.
final splashDoneProvider = NotifierProvider<SplashDone, bool>(SplashDone.new);

class SplashDone extends Notifier<bool> {
  @override
  bool build() => false;
  void done() => state = true;
}

/// The first screen on every launch: the RevPay logo beating like a heart
/// on white, before onboarding or sign-in.
class SplashScreen extends ConsumerStatefulWidget {
  const SplashScreen({super.key, this.animate = true});

  /// False in screenshots, which need a still frame.
  final bool animate;

  @override
  ConsumerState<SplashScreen> createState() => _SplashScreenState();
}

class _SplashScreenState extends ConsumerState<SplashScreen> with SingleTickerProviderStateMixin {
  late final _beat = AnimationController(vsync: this, duration: const Duration(milliseconds: 1100));

  // lub-dub: up, settle, a smaller second beat, then rest.
  late final _scale = TweenSequence<double>([
    TweenSequenceItem(tween: Tween(begin: 1.0, end: 1.14).chain(CurveTween(curve: Curves.easeOut)), weight: 14),
    TweenSequenceItem(tween: Tween(begin: 1.14, end: 0.97).chain(CurveTween(curve: Curves.easeIn)), weight: 14),
    TweenSequenceItem(tween: Tween(begin: 0.97, end: 1.08).chain(CurveTween(curve: Curves.easeOut)), weight: 12),
    TweenSequenceItem(tween: Tween(begin: 1.08, end: 1.0).chain(CurveTween(curve: Curves.easeInOut)), weight: 20),
    TweenSequenceItem(tween: ConstantTween(1.0), weight: 40),
  ]).animate(_beat);

  @override
  void initState() {
    super.initState();
    final d = ref.read(splashDurationProvider);
    if (widget.animate && d > Duration.zero) _beat.repeat();
    Future.delayed(d, () {
      if (mounted) ref.read(splashDoneProvider.notifier).done();
    });
  }

  @override
  void dispose() {
    _beat.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        backgroundColor: Colors.white,
        body: SafeArea(
          child: Column(children: [
            const Spacer(flex: 5),
            Center(child: ScaleTransition(scale: _scale, child: const AppLogoFull(width: 230))),
            const Spacer(flex: 4),
            const Text('KRA eTIMS invoicing',
                style: TextStyle(fontFamily: font, color: AppColors.muted, fontSize: 15, fontWeight: FontWeight.w500, letterSpacing: 0.3)),
            const SizedBox(height: 28),
          ]),
        ),
      );
}
