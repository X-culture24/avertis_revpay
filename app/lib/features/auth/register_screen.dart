import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api.dart';
import '../../core/providers.dart';
import '../../core/theme.dart';
import '../../widgets/common.dart';

/// Business registration in three steps: you, the business, the device.
class RegisterScreen extends ConsumerStatefulWidget {
  const RegisterScreen({super.key});

  @override
  ConsumerState<RegisterScreen> createState() => _RegisterScreenState();
}

class _RegisterScreenState extends ConsumerState<RegisterScreen> {
  final _forms = [GlobalKey<FormState>(), GlobalKey<FormState>(), GlobalKey<FormState>()];
  final _c = {
    for (final k in ['full_name', 'email', 'password', 'confirm', 'company_name', 'tin', 'contact_phone', 'business_address', 'business_type', 'device_serial_number'])
      k: TextEditingController(),
  };
  String _deviceType = 'oscu';
  int _step = 0;
  bool _busy = false;
  bool _hide = true;
  Map<String, String> _serverErrors = {};

  static const _stepOf = {
    'full_name': 0, 'email': 0, 'password': 0,
    'company_name': 1, 'tin': 1, 'contact_phone': 1, 'business_address': 1, 'business_type': 1,
    'device_serial_number': 2, 'device_type': 2,
  };

  @override
  void dispose() {
    for (final c in _c.values) {
      c.dispose();
    }
    super.dispose();
  }

  String? _required(String? v, String what) => (v ?? '').trim().isEmpty ? 'Enter $what' : null;
  String? _server(String key) => _serverErrors[key];

  Future<void> _next() async {
    if (!_forms[_step].currentState!.validate()) return;
    if (_step < 2) {
      setState(() => _step++);
      return;
    }
    setState(() {
      _busy = true;
      _serverErrors = {};
    });
    final form = {
      for (final e in _c.entries)
        if (e.key != 'confirm' && e.value.text.trim().isNotEmpty) e.key: e.key == 'password' ? e.value.text : e.value.text.trim(),
      'device_type': _deviceType,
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

  Widget _field(String key, String label,
      {TextInputType? keyboard, String? hint, String? Function(String?)? validator, bool obscure = false,
      TextCapitalization caps = TextCapitalization.none, int maxLines = 1, Widget? suffix}) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 14),
      child: TextFormField(
        controller: _c[key],
        keyboardType: keyboard,
        obscureText: obscure,
        textCapitalization: caps,
        maxLines: maxLines,
        autocorrect: false,
        onChanged: (_) {
          if (_serverErrors.containsKey(key)) setState(() => _serverErrors.remove(key));
        },
        decoration: InputDecoration(labelText: label, hintText: hint, errorText: _server(key), suffixIcon: suffix),
        validator: validator,
      ),
    );
  }

  List<Widget> _stepFields() => switch (_step) {
        0 => [
            _field('full_name', 'Full name', caps: TextCapitalization.words, validator: (v) => _required(v, 'your name')),
            _field('email', 'Email', keyboard: TextInputType.emailAddress, validator: (v) {
              final s = (v ?? '').trim();
              return RegExp(r'^[^@\s]+@[^@\s]+\.[^@\s]+$').hasMatch(s) ? null : 'Enter a valid email';
            }),
            _field('password', 'Password', obscure: _hide, hint: 'At least 8 characters',
                suffix: IconButton(
                  tooltip: _hide ? 'Show password' : 'Hide password',
                  icon: Icon(_hide ? Icons.visibility_outlined : Icons.visibility_off_outlined),
                  onPressed: () => setState(() => _hide = !_hide),
                ),
                validator: (v) => (v ?? '').length < 8 ? 'Use at least 8 characters' : null),
            _field('confirm', 'Confirm password', obscure: _hide,
                validator: (v) => v != _c['password']!.text ? 'Passwords do not match' : null),
          ],
        1 => [
            _field('company_name', 'Business name', caps: TextCapitalization.words, validator: (v) => _required(v, 'the business name')),
            _field('tin', 'KRA PIN', hint: 'e.g. P051234567X', caps: TextCapitalization.characters, validator: (v) {
              final s = (v ?? '').trim().toUpperCase();
              return RegExp(r'^[A-Z]\d{9}[A-Z]$').hasMatch(s) ? null : 'A KRA PIN is a letter, 9 digits and a letter';
            }),
            _field('contact_phone', 'Phone', keyboard: TextInputType.phone, hint: '07XX XXX XXX', validator: (v) => _required(v, 'a phone number')),
            _field('business_address', 'Business address', maxLines: 2, validator: (v) => _required(v, 'the address')),
            _field('business_type', 'Type of business (optional)', hint: 'e.g. Retail shop'),
          ],
        _ => [
            const Text('How will you send invoices to KRA?', style: TextStyle(fontWeight: FontWeight.w600)),
            const SizedBox(height: 10),
            _DeviceOption(
              selected: _deviceType == 'oscu',
              title: 'OSCU · online',
              text: 'Each invoice goes to KRA as you issue it. Needs internet at the till.',
              onTap: () => setState(() => _deviceType = 'oscu'),
            ),
            const SizedBox(height: 10),
            _DeviceOption(
              selected: _deviceType == 'vscu',
              title: 'VSCU · virtual',
              text: 'Invoices are queued and sent in batches. Works with patchy connections.',
              onTap: () => setState(() => _deviceType = 'vscu'),
            ),
            const SizedBox(height: 18),
            _field('device_serial_number', 'Device serial (optional)',
                hint: 'Leave blank and we will create one', caps: TextCapitalization.characters),
          ],
      };

  @override
  Widget build(BuildContext context) {
    const titles = ['Your details', 'Your business', 'KRA device'];
    return PopScope(
      canPop: _step == 0,
      onPopInvokedWithResult: (didPop, _) {
        if (!didPop) setState(() => _step--);
      },
      child: Scaffold(
        backgroundColor: Colors.white,
        appBar: AppBar(backgroundColor: Colors.white, title: const Text('Create account')),
        body: SafeArea(
          child: Column(children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(24, 4, 24, 0),
              child: Row(children: [
                for (var i = 0; i < 3; i++)
                  Expanded(
                    child: Container(
                      height: 5,
                      margin: EdgeInsets.only(right: i < 2 ? 8 : 0),
                      decoration: BoxDecoration(
                          color: i <= _step ? AppColors.ink : AppColors.border, borderRadius: BorderRadius.circular(2)),
                    ),
                  ),
              ]),
            ),
            Expanded(
              child: SingleChildScrollView(
                padding: const EdgeInsets.all(24),
                child: Form(
                  key: _forms[_step],
                  child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                    Text('STEP ${_step + 1} OF 3', style: const TextStyle(color: AppColors.muted, fontSize: 12, fontWeight: FontWeight.w600, letterSpacing: 1)),
                    const SizedBox(height: 4),
                    Text(titles[_step], style: const TextStyle(fontSize: 28, fontWeight: FontWeight.w700)),
                    const SizedBox(height: 20),
                    ..._stepFields(),
                  ]),
                ),
              ),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(24, 0, 24, 16),
              child: Row(children: [
                if (_step > 0) ...[
                  Expanded(
                    child: OutlinedButton(onPressed: _busy ? null : () => setState(() => _step--), child: const Text('Back')),
                  ),
                  const SizedBox(width: 12),
                ],
                Expanded(
                  flex: 2,
                  child: FilledButton(
                    onPressed: _busy ? null : _next,
                    child: _busy
                        ? const SizedBox(width: 22, height: 22, child: CircularProgressIndicator(strokeWidth: 2.5, color: Colors.white))
                        : Text(_step < 2 ? 'Continue' : 'Create account'),
                  ),
                ),
              ]),
            ),
          ]),
        ),
      ),
    );
  }
}

class _DeviceOption extends StatelessWidget {
  const _DeviceOption({required this.selected, required this.title, required this.text, required this.onTap});
  final bool selected;
  final String title;
  final String text;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) => InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(18),
        child: Container(
          padding: const EdgeInsets.all(16),
          decoration: BoxDecoration(
            color: selected ? AppColors.ink : AppColors.surface,
            borderRadius: BorderRadius.circular(18),
          ),
          child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Icon(selected ? Icons.check_circle_rounded : Icons.radio_button_off, color: selected ? Colors.white : AppColors.faint),
            const SizedBox(width: 12),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                Text(title, style: TextStyle(fontWeight: FontWeight.w600, color: selected ? Colors.white : AppColors.ink)),
                const SizedBox(height: 3),
                Text(text, style: TextStyle(color: selected ? Colors.white70 : AppColors.muted, fontSize: 13)),
              ]),
            ),
          ]),
        ),
      );
}
