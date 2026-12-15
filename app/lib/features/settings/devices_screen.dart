import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api.dart';
import '../../core/format.dart';
import '../../core/providers.dart';
import '../../core/theme.dart';
import '../../models/models.dart';
import '../../widgets/common.dart';
import '../../widgets/result_screen.dart';

class DevicesScreen extends ConsumerWidget {
  const DevicesScreen({super.key});

  void _changed(WidgetRef ref) {
    ref.invalidate(devicesProvider);
    ref.invalidate(dashboardProvider);
    ref.read(sessionProvider.notifier).refreshUser().ignore();
  }

  Future<void> _add(BuildContext context, WidgetRef ref) async {
    final form = await showModalBottomSheet<Json>(
      context: context,
      isScrollControlled: true,
      showDragHandle: true,
      useSafeArea: true,
      builder: (_) => const _AddDeviceSheet(),
    );
    if (form == null || !context.mounted) return;
    if (!await confirm(context,
        title: 'Register this device with KRA?',
        message: 'KRA will be asked to initialise the device for your KRA PIN.',
        action: 'Register',
        details: [
          ('Type', form['device_type'] == 'vscu' ? 'VSCU · virtual' : 'OSCU · online'),
          ('Name', '${form['device_name'] ?? 'Generated'}'),
          ('Serial', '${form['serial_number'] ?? 'Generated'}'),
        ])) {
      return;
    }
    if (!context.mounted) return;
    try {
      final r = await ref.read(repoProvider).addDevice(form);
      _changed(ref);
      if (!context.mounted) return;
      final d = r.device;
      showResult(
        context,
        ResultArgs(
          kind: d.active ? ResultKind.success : ResultKind.pending,
          title: d.active ? 'Device registered' : 'Device added',
          message: r.message.isNotEmpty
              ? r.message
              : (d.active ? 'KRA initialised the device. You can issue invoices now.' : 'Activate it with KRA to start issuing invoices.'),
          details: [('Name', d.name), ('Serial', d.serial), ('Type', d.typeLabel), ('Status', d.active ? 'Active' : 'Not active')],
        ),
      );
    } catch (e) {
      if (context.mounted) toast(context, ApiException.from(e).message, error: true);
    }
  }

  Future<void> _activate(BuildContext context, WidgetRef ref, Device d) async {
    if (!await confirm(context,
        title: 'Activate with KRA?',
        message: 'KRA will be asked to initialise this device. Its serial must be registered with KRA for your PIN.',
        action: 'Activate',
        details: [('Name', d.name), ('Serial', d.serial)])) {
      return;
    }
    if (!context.mounted) return;
    try {
      final msg = await ref.read(repoProvider).activateDevice(d.serial);
      _changed(ref);
      if (!context.mounted) return;
      showResult(
        context,
        ResultArgs(
          title: 'Device activated',
          message: msg.isEmpty ? 'You can issue invoices with this device now.' : msg,
          details: [('Name', d.name), ('Serial', d.serial), ('Type', d.typeLabel)],
        ),
      );
    } catch (e) {
      if (context.mounted) toast(context, ApiException.from(e).message, error: true);
    }
  }

  Future<void> _sync(BuildContext context, WidgetRef ref, Device d) async {
    if (!await confirm(context,
        title: 'Sync with KRA?',
        message: 'The device\'s codes and settings will be refreshed from KRA.',
        action: 'Sync',
        details: [('Device', d.name)])) {
      return;
    }
    if (!context.mounted) return;
    if (await runAction(context, () => ref.read(repoProvider).syncDevice(d.id))) _changed(ref);
  }

  Future<void> _rename(BuildContext context, WidgetRef ref, Device d) async {
    final c = TextEditingController(text: d.name);
    final name = await showDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Rename device'),
        content: TextField(controller: c, autofocus: true, decoration: const InputDecoration(labelText: 'Name')),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx), child: const Text('Cancel')),
          TextButton(onPressed: () => Navigator.pop(ctx, c.text.trim()), child: const Text('Save')),
        ],
      ),
    );
    if (name == null || name.isEmpty || name == d.name || !context.mounted) return;
    if (!await confirm(context, title: 'Rename device?', message: 'The name helps you tell devices apart. KRA identifies the device by its serial.', action: 'Rename',
        details: [('From', d.name), ('To', name)])) {
      return;
    }
    if (!context.mounted) return;
    if (await runAction(context, () => ref.read(repoProvider).renameDevice(d.id, name), done: 'Device renamed')) _changed(ref);
  }

  Future<void> _delete(BuildContext context, WidgetRef ref, Device d) async {
    if (!await confirm(context,
        title: 'Remove ${d.name.isEmpty ? 'device' : d.name}?',
        message: 'Devices that have issued invoices cannot be removed; KRA records must stay linked to them.',
        action: 'Remove',
        destructive: true)) {
      return;
    }
    if (!context.mounted) return;
    if (await runAction(context, () => ref.read(repoProvider).deleteDevice(d.id), done: 'Device removed')) _changed(ref);
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final value = ref.watch(devicesProvider);
    return Scaffold(
      appBar: AppBar(
        title: const Text('KRA devices'),
        actions: [IconButton(tooltip: 'Add device', icon: const Icon(Icons.add_rounded), onPressed: () => _add(context, ref))],
      ),
      body: AsyncBody(
        value: value,
        onRetry: () => ref.invalidate(devicesProvider),
        data: (list) => RefreshIndicator(
          onRefresh: () => ref.refresh(devicesProvider.future),
          child: list.isEmpty
              ? ListView(children: [
                  const SizedBox(height: 80),
                  EmptyState(
                    icon: Icons.point_of_sale_outlined,
                    title: 'No KRA device',
                    message: 'You need an active device to issue invoices.',
                    action: FilledButton.icon(
                      onPressed: () => _add(context, ref),
                      icon: const Icon(Icons.add),
                      label: const Text('Register a device'),
                      style: FilledButton.styleFrom(minimumSize: const Size(200, 48)),
                    ),
                  ),
                ])
              : ListView.separated(
                  padding: const EdgeInsets.fromLTRB(20, 8, 20, 32),
                  itemCount: list.length,
                  separatorBuilder: (_, _) => const SizedBox(height: 14),
                  itemBuilder: (_, i) => _DeviceCard(
                    device: list[i],
                    onSync: () => _sync(context, ref, list[i]),
                    onActivate: () => _activate(context, ref, list[i]),
                    onRename: () => _rename(context, ref, list[i]),
                    onDelete: () => _delete(context, ref, list[i]),
                  ),
                ),
        ),
      ),
    );
  }
}

class _DeviceCard extends StatelessWidget {
  const _DeviceCard({required this.device, required this.onSync, required this.onActivate, required this.onRename, required this.onDelete});
  final Device device;
  final VoidCallback onSync, onActivate, onRename, onDelete;

  @override
  Widget build(BuildContext context) {
    final d = device;
    final color = switch (d.status) { 'active' => AppColors.success, 'failed' => AppColors.error, _ => AppColors.warning };
    return Card(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(18, 14, 6, 16),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Row(children: [
            CircleIcon(d.type == 'vscu' ? Icons.cloud_queue_rounded : Icons.point_of_sale_rounded, size: 42, dark: d.active),
            const SizedBox(width: 12),
            Expanded(
              child: Text(d.name.isEmpty ? d.typeLabel : d.name, style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w700)),
            ),
            Pill(d.status[0].toUpperCase() + d.status.substring(1), color),
            ActionsMenu(actions: [
              MenuAction('Check connection', Icons.sync, onSync),
              if (!d.active) MenuAction('Activate with KRA', Icons.power_settings_new, onActivate),
              MenuAction('Rename', Icons.edit_outlined, onRename),
              MenuAction('Remove', Icons.delete_outline, onDelete, destructive: true),
            ]),
          ]),
          Padding(
            padding: const EdgeInsets.only(right: 12),
            child: Column(children: [
              InfoRow('Serial', d.serial, selectable: true),
              InfoRow('Type', d.typeLabel),
              InfoRow('Branch', d.branch),
              InfoRow('KRA key', d.hasKey ? 'Received' : 'Not yet'),
              InfoRow('Last sync', ago(d.lastSync)),
            ]),
          ),
          if (!d.active)
            Padding(
              padding: const EdgeInsets.only(top: 8, right: 12),
              child: FilledButton(onPressed: onActivate, child: const Text('Activate with KRA')),
            ),
        ]),
      ),
    );
  }
}

class _AddDeviceSheet extends StatefulWidget {
  const _AddDeviceSheet();

  @override
  State<_AddDeviceSheet> createState() => _AddDeviceSheetState();
}

class _AddDeviceSheetState extends State<_AddDeviceSheet> {
  final _name = TextEditingController();
  final _serial = TextEditingController();
  String _type = 'oscu';

  @override
  void dispose() {
    _name.dispose();
    _serial.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Padding(
        padding: EdgeInsets.fromLTRB(20, 0, 20, MediaQuery.viewInsetsOf(context).bottom + 20),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          const SheetTitle('Register a device', subtitle: 'It is registered with KRA straight away.'),
          SegmentedButton<String>(
            segments: const [
              ButtonSegment(value: 'oscu', label: Text('OSCU · online')),
              ButtonSegment(value: 'vscu', label: Text('VSCU · virtual')),
            ],
            selected: {_type},
            onSelectionChanged: (s) => setState(() => _type = s.first),
          ),
          const SizedBox(height: 14),
          TextField(controller: _name, decoration: const InputDecoration(labelText: 'Name (optional)', hintText: 'e.g. Front till')),
          const SizedBox(height: 12),
          TextField(
            controller: _serial,
            textCapitalization: TextCapitalization.characters,
            decoration: const InputDecoration(labelText: 'Serial number (optional)', hintText: 'Leave blank to generate one'),
          ),
          const SizedBox(height: 20),
          FilledButton(
            onPressed: () => Navigator.pop(context, {
              'device_type': _type,
              if (_name.text.trim().isNotEmpty) 'device_name': _name.text.trim(),
              if (_serial.text.trim().isNotEmpty) 'serial_number': _serial.text.trim(),
            }),
            child: const Text('Register with KRA'),
          ),
        ]),
      );
}
