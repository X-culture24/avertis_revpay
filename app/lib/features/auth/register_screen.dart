import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api.dart';
import '../../core/providers.dart';
import '../../core/theme.dart';
import '../../widgets/common.dart';

/// Kenyan mobile numbers: 07…, 01…, 254… or +254…, nine digits after the
/// prefix. Returns +2547XXXXXXXX, or null when it is not one.
String? normalizeKenyanPhone(String input) {
  final d = input.replaceAll(RegExp(r'[^\d+]'), '');
  final m = RegExp(r'^(?:\+?254|0)?([17]\d{8})$').firstMatch(d);
  return m == null ? null : '+254${m.group(1)}';
}

/// A KRA PIN: a letter, nine digits and a letter (P051234567X).
bool validKraPin(String s) => RegExp(r'^[A-Z]\d{9}[A-Z]$').hasMatch(s.trim().toUpperCase());

/// 0 (empty) to 4 (strong): length, mixed case, digits, symbols.
int passwordStrength(String p) {
  if (p.isEmpty) return 0;
  var score = 0;
  if (p.length >= 8) score++;
  if (p.length >= 12) score++;
  if (RegExp(r'[a-z]').hasMatch(p) && RegExp(r'[A-Z]').hasMatch(p)) score++;
  if (RegExp(r'\d').hasMatch(p) && RegExp(r'[^A-Za-z0-9]').hasMatch(p)) score++;
  return p.length < 8 ? 1 : score.clamp(1, 4);
}

const _businessTypes = ['Retail shop', 'Wholesale', 'Restaurant & café', 'Hardware', 'Pharmacy', 'Services', 'Other'];

/// Registration in three short steps (you, the business, KRA), each with
/// large headings, checks as you type and a review before the account is
/// created.
class RegisterScreen extends ConsumerStatefulWidget {
  const RegisterScreen({super.key});

  @override
  ConsumerState<RegisterScreen> createState() => _RegisterScreenState();
}

class _RegisterScreenState extends ConsumerState<RegisterScreen> {
  final _forms = [GlobalKey<FormState>(), GlobalKey<FormState>(), GlobalKey<FormState>()];
  final _c = {
    for (final k in ['full_name', 'email', 'contact_phone', 'password', 'company_name', 'tin', 'business_address', 'device_serial_number'])
      k: TextEditingController(),
  };
  String _businessType = '';
  String _deviceType = 'oscu';
  bool _haveSerial = false;
  int _step = 0;
  bool _busy = false;
  bool _hide = true;
  Map<String, String> _serverErrors = {};

  static const _stepOf = {
    'full_name': 0, 'email': 0, 'contact_phone': 0, 'password': 0,
    'company_name': 1, 'tin': 1, 'business_address': 1, 'business_type': 1,
    'device_serial_number': 2, 'device_type': 2,
  };

  static const _headlines = <List<(String, bool)>>[
    [('Let\'s start with ', false), ('you', true)],
    [('Tell us about your ', false), ('business', true)],
    [('Connect to ', false), ('KRA eTIMS', true)],
  ];
  static const _subtitles = [
    'Your sign-in details. It takes about a minute.',
    'As it appears on your KRA PIN certificate.',
    'How your invoices reach KRA. You can change this later.',
  ];

  @override
  void initState() {
    super.initState();
    for (final k in ['password', 'tin']) {
      _c[k]!.addListener(() => setState(() {}));
    }
  }

  @override
  void dispose() {
    for (final c in _c.values) {
      c.dispose();
    }
    super.dispose();
  }

  String _t(String k) => _c[k]!.text.trim();
  bool get _typed => _c.values.any((c) => c.text.trim().isNotEmpty);

  Future<void> _next() async {
    FocusScope.of(context).unfocus();
    if (!_forms[_step].currentState!.validate()) return;
    if (_step < 2) {
      setState(() => _step++);
      return;
    }
    final phone = normalizeKenyanPhone(_t('contact_phone')) ?? _t('contact_phone');
    final serial = _haveSerial ? _t('device_serial_number') : '';
    if (!await confirm(context,
        title: 'Create your account?',
        message: 'Check your details. Your KRA PIN cannot be changed later.',
        action: 'Create',
        details: [
          ('Name', _t('full_name')),
          ('Email', _t('email').toLowerCase()),
          ('Phone', phone),
          ('Business', _t('company_name')),
          ('KRA PIN', _t('tin').toUpperCase()),
          ('Device', '${_deviceType.toUpperCase()}${serial.isEmpty ? ' · set up later' : ' · $serial'}'),
        ])) {
      return;
    }
    if (!mounted) return;
    setState(() {
      _busy = true;
      _serverErrors = {};
    });
    final form = {
      'full_name': _t('full_name'),
      'email': _t('email').toLowerCase(),
      'password': _c['password']!.text,
      'contact_phone': phone,
      'company_name': _t('company_name'),
      'tin': _t('tin').toUpperCase(),
      'business_address': _t('business_address'),
      if (_businessType.isNotEmpty) 'business_type': _businessType,
      'device_type': _deviceType,
      if (serial.isNotEmpty) 'device_serial_number': serial,
    };
    try {
      final msg = await ref.read(sessionProvider.notifier).register(form);
      if (mounted && msg.isNotEmpty) toast(context, msg);
    } catch (e) {
      final err = ApiException.from(e);
      if (!mounted) return;
      setState(() {
        _serverErrors = err.fields;
        if (err.fields.isNotEmpty) {
          _step = err.fields.keys.map((k) => _stepOf[k] ?? 2).reduce((a, b) => a < b ? a : b);
        }
      });
      toast(context, err.message, error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _leave() async {
    if (_busy) return;
    if (_step > 0) {
      setState(() => _step--);
      return;
    }
    final nav = Navigator.of(context);
    if (!_typed ||
        await confirm(context, title: 'Leave registration?', message: 'The details you entered will be lost.', action: 'Leave', destructive: true)) {
      for (final c in _c.values) {
        c.clear();
      }
      if (nav.mounted) nav.pop();
    }
  }

  Widget _field(String key, String label,
      {TextInputType? keyboard,
      String? hint,
      String? helper,
      String? Function(String?)? validator,
      bool obscure = false,
      TextCapitalization caps = TextCapitalization.none,
      Iterable<String>? autofill,
      List<TextInputFormatter>? formatters,
      TextInputAction action = TextInputAction.next,
      Widget? prefix,
      Widget? suffix}) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 16),
      child: TextFormField(
        controller: _c[key],
        keyboardType: keyboard,
        obscureText: obscure,
        textCapitalization: caps,
        autofillHints: autofill,
        inputFormatters: formatters,
        textInputAction: action,
        onFieldSubmitted: action == TextInputAction.done ? (_) => _next() : null,
        autocorrect: false,
        style: const TextStyle(fontSize: 17),
        onChanged: (_) {
          if (_serverErrors.containsKey(key)) setState(() => _serverErrors.remove(key));
        },
        decoration: InputDecoration(
          labelText: label,
          hintText: hint,
          helperText: helper,
          helperMaxLines: 2,
          errorText: _serverErrors[key],
          errorMaxLines: 2,
          prefixIcon: prefix,
          suffixIcon: suffix,
        ),
        validator: validator,
      ),
    );
  }

  List<Widget> _you() {
    final strength = passwordStrength(_c['password']!.text);
    const labels = ['', 'Too weak', 'Fair', 'Good', 'Strong'];
    return [
      _field('full_name', 'Full name',
          caps: TextCapitalization.words,
          autofill: const [AutofillHints.name],
          prefix: const Icon(Icons.person_outline_rounded),
          validator: (v) => (v ?? '').trim().split(RegExp(r'\s+')).length < 2 ? 'Enter your first and last name' : null),
      _field('email', 'Email',
          keyboard: TextInputType.emailAddress,
          autofill: const [AutofillHints.email],
          prefix: const Icon(Icons.mail_outline_rounded),
          validator: (v) => RegExp(r'^[^@\s]+@[^@\s]+\.[^@\s]+$').hasMatch((v ?? '').trim()) ? null : 'Enter a valid email'),
      _field('contact_phone', 'Mobile number',
          keyboard: TextInputType.phone,
          hint: '0712 345 678',
          autofill: const [AutofillHints.telephoneNumber],
          prefix: const Icon(Icons.phone_iphone_rounded),
          formatters: [FilteringTextInputFormatter.allow(RegExp(r'[\d+ ]')), LengthLimitingTextInputFormatter(16)],
          validator: (v) => normalizeKenyanPhone(v ?? '') == null ? 'Enter a Kenyan mobile number, e.g. 0712 345 678' : null),
      _field('password', 'Password',
          obscure: _hide,
          autofill: const [AutofillHints.newPassword],
          action: TextInputAction.done,
          prefix: const Icon(Icons.lock_outline_rounded),
          suffix: IconButton(
            tooltip: _hide ? 'Show password' : 'Hide password',
            icon: Icon(_hide ? Icons.visibility_outlined : Icons.visibility_off_outlined),
            onPressed: () => setState(() => _hide = !_hide),
          ),
          validator: (v) => (v ?? '').length < 8 ? 'Use at least 8 characters' : null),
      if (strength > 0)
        Padding(
          padding: const EdgeInsets.fromLTRB(4, 0, 4, 8),
          child: Row(children: [
            for (var i = 1; i <= 4; i++)
              Expanded(
                child: AnimatedContainer(
                  duration: const Duration(milliseconds: 200),
                  height: 4,
                  margin: const EdgeInsets.only(right: 6),
                  decoration: BoxDecoration(
                    color: i <= strength ? (strength < 2 ? AppColors.error : AppColors.ink) : AppColors.border,
                    borderRadius: BorderRadius.circular(2),
                  ),
                ),
              ),
            const SizedBox(width: 6),
            Text(labels[strength], style: TextStyle(fontSize: 13, fontWeight: FontWeight.w600, color: strength < 2 ? AppColors.error : AppColors.ink)),
          ]),
        ),
    ];
  }

  List<Widget> _business() => [
        _field('company_name', 'Business name',
            caps: TextCapitalization.words,
            autofill: const [AutofillHints.organizationName],
            prefix: const Icon(Icons.storefront_outlined),
            validator: (v) => (v ?? '').trim().isEmpty ? 'Enter the business name' : null),
        _field('tin', 'KRA PIN',
            hint: 'P051234567X',
            helper: 'A letter, 9 digits and a letter',
            caps: TextCapitalization.characters,
            prefix: const Icon(Icons.badge_outlined),
            formatters: [
              FilteringTextInputFormatter.allow(RegExp(r'[A-Za-z0-9]')),
              LengthLimitingTextInputFormatter(11),
              TextInputFormatter.withFunction((_, v) => v.copyWith(text: v.text.toUpperCase())),
            ],
            suffix: validKraPin(_c['tin']!.text) ? const Icon(Icons.check_circle_rounded, color: AppColors.ink) : null,
            validator: (v) => validKraPin(v ?? '') ? null : 'A KRA PIN is a letter, 9 digits and a letter'),
        _field('business_address', 'Town and street',
            hint: 'e.g. Moi Avenue, Eldoret',
            caps: TextCapitalization.words,
            autofill: const [AutofillHints.fullStreetAddress],
            action: TextInputAction.done,
            prefix: const Icon(Icons.place_outlined),
            validator: (v) => (v ?? '').trim().isEmpty ? 'Enter where the business is' : null),
        const Padding(
          padding: EdgeInsets.fromLTRB(4, 4, 0, 10),
          child: Text('What do you sell? (optional)', style: TextStyle(fontSize: 15, fontWeight: FontWeight.w600)),
        ),
        Wrap(spacing: 8, runSpacing: 8, children: [
          for (final t in _businessTypes)
            ChoiceChip(
              label: Text(t),
              selected: _businessType == t,
              showCheckmark: false,
              labelStyle: TextStyle(fontSize: 14, color: _businessType == t ? Colors.white : AppColors.ink),
              onSelected: (on) => setState(() => _businessType = on ? t : ''),
            ),
        ]),
      ];

  List<Widget> _kra() => [
        _DeviceOption(
          selected: _deviceType == 'oscu',
          icon: Icons.wifi_rounded,
          title: 'Online (OSCU)',
          text: 'Each invoice goes to KRA as you issue it. Best for shops with steady internet.',
          onTap: () => setState(() => _deviceType = 'oscu'),
        ),
        const SizedBox(height: 12),
        _DeviceOption(
          selected: _deviceType == 'vscu',
          icon: Icons.cloud_sync_outlined,
          title: 'Virtual (VSCU)',
          text: 'Invoices are queued and sent in batches. Works with patchy connections.',
          onTap: () => setState(() => _deviceType = 'vscu'),
        ),
        const SizedBox(height: 22),
        const Text('Do you have a KRA device serial?', style: TextStyle(fontSize: 15, fontWeight: FontWeight.w600)),
        const SizedBox(height: 10),
        SegmentedButton<bool>(
          segments: const [
            ButtonSegment(value: false, label: Text('Set up later')),
            ButtonSegment(value: true, label: Text('Yes, I have one')),
          ],
          selected: {_haveSerial},
          showSelectedIcon: false,
          onSelectionChanged: (s) => setState(() => _haveSerial = s.first),
        ),
        const SizedBox(height: 14),
        if (_haveSerial)
          _field('device_serial_number', 'Device serial',
              hint: 'From your eTIMS registration',
              caps: TextCapitalization.characters,
              action: TextInputAction.done,
              prefix: const Icon(Icons.qr_code_2_rounded),
              validator: (v) => RegExp(r'^[A-Za-z0-9._-]{3,50}$').hasMatch((v ?? '').trim())
                  ? null
                  : 'Letters, digits, ".", "_" and "-" only (3 to 50 characters)')
        else
          const Text(
            'We will create your account now. Add the serial KRA gives you under More → KRA devices to start issuing invoices.',
            style: TextStyle(color: AppColors.muted, height: 1.4),
          ),
      ];

  @override
  Widget build(BuildContext context) {
    final steps = [_you, _business, _kra];
    return PopScope(
      canPop: _step == 0 && !_typed && !_busy,
      onPopInvokedWithResult: (didPop, _) {
        if (!didPop) _leave();
      },
      child: Scaffold(
        appBar: AppBar(
          leading: IconButton(
            tooltip: _step == 0 ? 'Close' : 'Back',
            icon: Icon(_step == 0 ? Icons.close_rounded : Icons.arrow_back_rounded),
            onPressed: _leave,
          ),
          title: Text('Step ${_step + 1} of 3', style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w600, color: AppColors.muted)),
        ),
        body: SafeArea(
          child: Column(children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(24, 0, 24, 0),
              child: Row(children: [
                for (var i = 0; i < 3; i++)
                  Expanded(
                    child: AnimatedContainer(
                      duration: const Duration(milliseconds: 300),
                      height: 6,
                      margin: EdgeInsets.only(right: i < 2 ? 8 : 0),
                      decoration: BoxDecoration(color: i <= _step ? AppColors.ink : AppColors.border, borderRadius: BorderRadius.circular(3)),
                    ),
                  ),
              ]),
            ),
            Expanded(
              child: SingleChildScrollView(
                padding: const EdgeInsets.fromLTRB(24, 26, 24, 24),
                child: AutofillGroup(
                  child: Form(
                    key: _forms[_step],
                    child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                      Text.rich(
                        TextSpan(children: [
                          for (final (t, strong) in _headlines[_step])
                            TextSpan(text: t, style: TextStyle(fontWeight: strong ? FontWeight.w700 : FontWeight.w300)),
                        ]),
                        style: const TextStyle(fontFamily: font, fontSize: 34, height: 1.15, letterSpacing: -0.6, color: AppColors.ink),
                      ),
                      const SizedBox(height: 8),
                      Text(_subtitles[_step], style: const TextStyle(color: AppColors.muted, fontSize: 16, height: 1.4)),
                      const SizedBox(height: 26),
                      ...steps[_step](),
                    ]),
                  ),
                ),
              ),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(24, 0, 24, 16),
              child: FilledButton(
                style: FilledButton.styleFrom(minimumSize: const Size.fromHeight(58), textStyle: const TextStyle(fontFamily: font, fontSize: 17, fontWeight: FontWeight.w700)),
                onPressed: _busy ? null : _next,
                child: _busy
                    ? const SizedBox(width: 22, height: 22, child: CircularProgressIndicator(strokeWidth: 2.5, color: Colors.white))
                    : Text(_step < 2 ? 'Continue' : 'Review and create account'),
              ),
            ),
          ]),
        ),
      ),
    );
  }
}

class _DeviceOption extends StatelessWidget {
  const _DeviceOption({required this.selected, required this.icon, required this.title, required this.text, required this.onTap});
  final bool selected;
  final IconData icon;
  final String title;
  final String text;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) => Semantics(
        selected: selected,
        button: true,
        child: InkWell(
          onTap: onTap,
          borderRadius: BorderRadius.circular(18),
          child: AnimatedContainer(
            duration: const Duration(milliseconds: 200),
            padding: const EdgeInsets.all(18),
            decoration: BoxDecoration(
              color: selected ? AppColors.ink : Colors.white,
              borderRadius: BorderRadius.circular(18),
              border: Border.all(color: selected ? AppColors.ink : AppColors.border),
            ),
            child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Icon(icon, color: selected ? Colors.white : AppColors.ink, size: 26),
              const SizedBox(width: 14),
              Expanded(
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                  Text(title, style: TextStyle(fontSize: 17, fontWeight: FontWeight.w700, color: selected ? Colors.white : AppColors.ink)),
                  const SizedBox(height: 4),
                  Text(text, style: TextStyle(color: selected ? Colors.white70 : AppColors.muted, fontSize: 14, height: 1.35)),
                ]),
              ),
              const SizedBox(width: 8),
              Icon(selected ? Icons.check_circle_rounded : Icons.radio_button_off, color: selected ? Colors.white : AppColors.faint),
            ]),
          ),
        ),
      );
}
