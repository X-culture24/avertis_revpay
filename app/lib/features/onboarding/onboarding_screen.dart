import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/providers.dart';
import '../../core/theme.dart';
import '../../widgets/logo.dart';

/// Whether the welcome pages have been seen on this phone.
const onboardedKey = 'onboarded';

/// A headline in two weights, as in the Gava Mkononi app: the key phrase
/// bold and white, the rest light.
typedef Headline = List<(String text, bool strong)>;

class _Page {
  const _Page(this.image, this.headline, this.body);
  final String image;
  final Headline headline;
  final String body;
}

const _pages = [
  _Page('assets/onboarding/onboarding-1.jpg', [
    ('Paperwork ', false),
    ('slowing your business', true),
    (' down?', false),
  ], 'Receipts, VAT and KRA rules should not keep you up at night.'),
  _Page('assets/onboarding/onboarding-2.jpg', [
    ('Issue ', false),
    ('KRA-approved invoices', true),
    (' in seconds', false),
  ], 'Create an eTIMS invoice on your phone and share the receipt on the spot.'),
  _Page('assets/onboarding/onboarding-3.jpg', [
    ('Grow with ', false),
    ('confidence', true),
    (', stay ', false),
    ('compliant', true),
  ], 'Every sale recorded and every report ready, so you are always KRA-ready.'),
];

/// Three full-screen photos under a black shade, with large text. Shown
/// before the first sign-in; Skip jumps to the last page.
class OnboardingScreen extends ConsumerStatefulWidget {
  const OnboardingScreen({super.key, this.initialPage = 0});
  final int initialPage;

  @override
  ConsumerState<OnboardingScreen> createState() => _OnboardingScreenState();
}

class _OnboardingScreenState extends ConsumerState<OnboardingScreen> {
  late final _pager = PageController(initialPage: widget.initialPage);
  late int _page = widget.initialPage;

  bool get _last => _page == _pages.length - 1;

  @override
  void dispose() {
    _pager.dispose();
    super.dispose();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    for (final p in _pages) {
      precacheImage(AssetImage(p.image), context);
    }
  }

  void _go(int page) => _pager.animateToPage(page, duration: const Duration(milliseconds: 350), curve: Curves.easeOutCubic);

  Future<void> _finish({required bool register}) async {
    await ref.read(prefsProvider).setBool(onboardedKey, true);
    if (!mounted) return;
    context.go('/login');
    if (register) context.push('/register');
  }

  @override
  Widget build(BuildContext context) {
    final bottom = MediaQuery.paddingOf(context).bottom;
    return Scaffold(
      backgroundColor: Colors.black,
      body: Stack(fit: StackFit.expand, children: [
        PageView.builder(
          controller: _pager,
          itemCount: _pages.length,
          onPageChanged: (i) => setState(() => _page = i),
          itemBuilder: (_, i) => _Slide(page: _pages[i]),
        ),
        // Top: logo, progress, skip.
        SafeArea(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(24, 10, 12, 0),
            child: Column(children: [
              Row(children: [
                const AppLogo(size: 38, inverse: true),
                const SizedBox(width: 10),
                const Text('Revpay', style: TextStyle(color: Colors.white, fontSize: 20, fontWeight: FontWeight.w700)),
                const Spacer(),
                AnimatedOpacity(
                  opacity: _last ? 0 : 1,
                  duration: const Duration(milliseconds: 200),
                  child: TextButton(
                    onPressed: _last ? null : () => _go(_pages.length - 1),
                    style: TextButton.styleFrom(foregroundColor: Colors.white, textStyle: const TextStyle(fontFamily: font, fontSize: 17, fontWeight: FontWeight.w600)),
                    child: const Text('Skip'),
                  ),
                ),
              ]),
              const SizedBox(height: 14),
              Padding(
                padding: const EdgeInsets.only(right: 12),
                child: Row(children: [
                  for (var i = 0; i < _pages.length; i++)
                    Expanded(
                      child: Semantics(
                        label: 'Page ${i + 1} of ${_pages.length}',
                        child: AnimatedContainer(
                          duration: const Duration(milliseconds: 300),
                          height: 5,
                          margin: EdgeInsets.only(right: i < _pages.length - 1 ? 8 : 0),
                          decoration: BoxDecoration(
                            color: i <= _page ? Colors.white : Colors.white24,
                            borderRadius: BorderRadius.circular(3),
                          ),
                        ),
                      ),
                    ),
                ]),
              ),
            ]),
          ),
        ),
        // Bottom: buttons.
        Positioned(
          left: 24,
          right: 24,
          bottom: bottom + 20,
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            FilledButton(
              style: FilledButton.styleFrom(
                backgroundColor: Colors.white,
                foregroundColor: AppColors.ink,
                minimumSize: const Size.fromHeight(60),
                textStyle: const TextStyle(fontFamily: font, fontSize: 18, fontWeight: FontWeight.w700),
              ),
              onPressed: _last ? () => _finish(register: true) : () => _go(_page + 1),
              child: Text(_last ? 'Create account' : 'Next'),
            ),
            AnimatedSize(
              duration: const Duration(milliseconds: 250),
              child: _last
                  ? Padding(
                      padding: const EdgeInsets.only(top: 12),
                      child: OutlinedButton(
                        style: OutlinedButton.styleFrom(
                          foregroundColor: Colors.white,
                          side: const BorderSide(color: Colors.white70, width: 1.4),
                          minimumSize: const Size.fromHeight(60),
                          textStyle: const TextStyle(fontFamily: font, fontSize: 18, fontWeight: FontWeight.w600),
                        ),
                        onPressed: () => _finish(register: false),
                        child: const Text('I already have an account'),
                      ),
                    )
                  : const SizedBox(width: double.infinity),
            ),
          ]),
        ),
      ]),
    );
  }
}

class _Slide extends StatelessWidget {
  const _Slide({required this.page});
  final _Page page;

  @override
  Widget build(BuildContext context) {
    final bottom = MediaQuery.paddingOf(context).bottom;
    return Stack(fit: StackFit.expand, children: [
      Image.asset(page.image, fit: BoxFit.cover, alignment: Alignment.topCenter),
      // The black shade: light at the top for the logo, solid behind the text.
      const DecoratedBox(
        decoration: BoxDecoration(
          gradient: LinearGradient(
            begin: Alignment.topCenter,
            end: Alignment.bottomCenter,
            stops: [0, 0.22, 0.45, 0.68, 1],
            colors: [Color(0xB3000000), Color(0x33000000), Color(0x59000000), Color(0xE6000000), Colors.black],
          ),
        ),
      ),
      Positioned(
        left: 28,
        right: 28,
        bottom: bottom + 196,
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Text.rich(
            TextSpan(children: [
              for (final (t, strong) in page.headline)
                TextSpan(
                  text: t,
                  style: TextStyle(fontWeight: strong ? FontWeight.w700 : FontWeight.w300, color: strong ? Colors.white : Colors.white70),
                ),
            ]),
            style: const TextStyle(fontFamily: font, fontSize: 40, height: 1.12, letterSpacing: -0.8),
          ),
          const SizedBox(height: 16),
          Text(page.body, style: const TextStyle(color: Colors.white70, fontSize: 18, height: 1.45)),
        ]),
      ),
    ]);
  }
}
