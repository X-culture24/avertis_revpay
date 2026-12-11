import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api.dart';
import '../../core/providers.dart';
import '../../core/theme.dart';
import '../../widgets/common.dart';

final _profileProvider = FutureProvider.autoDispose((ref) => ref.watch(repoProvider).profile());

class ProfileScreen extends ConsumerWidget {
  const ProfileScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final value = ref.watch(_profileProvider);
    return Scaffold(
      appBar: AppBar(title: const Text('Business profile')),
      body: AsyncBody(
        value: value,
        onRetry: () => ref.invalidate(_profileProvider),
        data: (p) => _ProfileForm(
          key: ValueKey(p.company.id),
          values: {
            'full_name': p.user.fullName,
            'company_name': p.company.name,
            'contact_phone': p.company.phone,
            'business_address': p.company.address,
          },
          readOnly: {
            'Email': p.user.email,
            'KRA PIN': p.company.tin,
            'Status': p.company.status,
            if (p.company.businessType.isNotEmpty) 'Business type': p.company.businessType,
            'Environment': p.company.sandbox ? 'KRA sandbox' : 'KRA production',
          },
        ),
      ),
    );
  }
}

class _ProfileForm extends ConsumerStatefulWidget {
  const _ProfileForm({super.key, required this.values, required this.readOnly});
  final Map<String, String> values;
  final Map<String, String> readOnly;

  @override
  ConsumerState<_ProfileForm> createState() => _ProfileFormState();
}

class _ProfileFormState extends ConsumerState<_ProfileForm> {
  final _form = GlobalKey<FormState>();
  late final _c = {for (final e in widget.values.entries) e.key: TextEditingController(text: e.value)};
  Map<String, String> _errors = {};
  bool _busy = false;

  static const _labels = {
    'full_name': 'Your name',
    'company_name': 'Business name',
    'contact_phone': 'Phone',
    'business_address': 'Business address',
  };

  @override
  void dispose() {
    for (final c in _c.values) {
      c.dispose();
    }
    super.dispose();
  }

  Future<void> _save() async {
    if (!_form.currentState!.validate()) return;
    final changes = {
      for (final e in _c.entries)
        if (e.value.text.trim() != widget.values[e.key]) e.key: e.value.text.trim(),
    };
    if (changes.isEmpty) {
      toast(context, 'Nothing to save');
      return;
    }
    setState(() {
      _busy = true;
      _errors = {};
    });
    try {
      await ref.read(repoProvider).updateProfile(changes);
      await ref.read(sessionProvider.notifier).refreshUser();
      ref.invalidate(_profileProvider);
      if (mounted) toast(context, 'Profile saved');
    } catch (e) {
      final err = ApiException.from(e);
      if (mounted) {
        setState(() => _errors = err.fields);
        toast(context, err.message, error: true);
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) => Form(
        key: _form,
        child: ListView(padding: const EdgeInsets.fromLTRB(20, 8, 20, 32), children: [
          SectionCard(
            title: 'Details',
            padding: const EdgeInsets.fromLTRB(14, 14, 14, 2),
            child: Column(children: [
              for (final e in _c.entries)
                Padding(
                  padding: const EdgeInsets.only(bottom: 12),
                  child: TextFormField(
                    controller: e.value,
                    maxLines: e.key == 'business_address' ? 2 : 1,
                    keyboardType: e.key == 'contact_phone' ? TextInputType.phone : null,
                    textCapitalization: e.key == 'contact_phone' ? TextCapitalization.none : TextCapitalization.words,
                    decoration: InputDecoration(labelText: _labels[e.key], errorText: _errors[e.key]),
                    validator: (v) => (v ?? '').trim().isEmpty ? 'Required' : null,
                  ),
                ),
            ]),
          ),
          const SizedBox(height: 24),
          SectionCard(
            title: 'Registered with KRA',
            child: Column(children: [for (final e in widget.readOnly.entries) InfoRow(e.key, e.value)]),
          ),
          const Padding(
            padding: EdgeInsets.fromLTRB(4, 8, 4, 16),
            child: Text('To change your email or KRA PIN, contact support.', style: TextStyle(color: AppColors.muted, fontSize: 13)),
          ),
          FilledButton(
            onPressed: _busy ? null : _save,
            child: _busy
                ? const SizedBox(width: 22, height: 22, child: CircularProgressIndicator(strokeWidth: 2.5, color: Colors.white))
                : const Text('Save changes'),
          ),
        ]),
      );
}
