import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../core/config.dart';
import '../../core/theme.dart';
import '../../widgets/common.dart';

class HelpScreen extends StatelessWidget {
  const HelpScreen({super.key});

  static const _faq = [
    ('What is eTIMS?', 'KRA\'s electronic Tax Invoice Management System. Every sale you record here is sent to KRA, which returns a receipt number, signature and QR code that customers can verify.'),
    ('OSCU or VSCU?', 'OSCU sends each invoice to KRA the moment you issue it. VSCU queues invoices and sends them in batches, which suits shops with unreliable internet.'),
    ('An invoice failed. What now?', 'Open it and tap “Send to KRA again”. Invoices that fail because KRA is unreachable are retried automatically up to five times. If KRA rejected the data, the reason is shown on the invoice.'),
    ('Which tax type should I use?', 'These are KRA\'s codes. B is standard VAT (16%) and the usual choice. E is the 8% rate (e.g. petroleum), C is zero-rated, A is exempt and D is for non-VAT items. Ask your tax adviser if unsure.'),
    ('Are prices with or without VAT?', 'Enter prices before VAT. The app adds tax for each item and shows the total before you issue the invoice.'),
    ('How do I give a customer their receipt?', 'Open the invoice and tap Share PDF to send it by WhatsApp, email or print it. KRA\'s rules allow a receipt only once KRA has approved the invoice.'),
    ('What is a reverse invoice?', 'When you buy from a seller who cannot issue an eTIMS invoice, such as a farmer, you issue the invoice for them. Use Reverse invoice on the home screen; KRA records it as your purchase, and it is not counted in your sales.'),
    ('What are X and Z reports?', 'KRA asks for daily reports. The X report shows sales since the last Z report and can be viewed any time. Close the day to issue a Z report, a permanent record; the next X report starts from zero. Find them under Reports → Daily X and Z reports.'),
  ];

  @override
  Widget build(BuildContext context) {
    void copy(String what, String v) {
      Clipboard.setData(ClipboardData(text: v));
      toast(context, '$what copied');
    }

    return Scaffold(
      appBar: AppBar(title: const Text('Help & support')),
      body: ListView(padding: const EdgeInsets.fromLTRB(20, 8, 20, 32), children: [
        SectionCard(
          title: 'Contact us',
          padding: const EdgeInsets.fromLTRB(16, 16, 16, 4),
          child: Column(children: [
            ListTile(
              contentPadding: EdgeInsets.zero,
              leading: const CircleIcon(Icons.email_outlined, size: 40),
              title: const Text(supportEmail),
              trailing: const Icon(Icons.copy, size: 18, color: AppColors.muted),
              onTap: () => copy('Email', supportEmail),
            ),
            ListTile(
              contentPadding: EdgeInsets.zero,
              leading: const CircleIcon(Icons.phone_outlined, size: 40),
              title: const Text(supportPhone),
              trailing: const Icon(Icons.copy, size: 18, color: AppColors.muted),
              onTap: () => copy('Phone number', supportPhone),
            ),
            ListTile(
              contentPadding: EdgeInsets.zero,
              leading: const CircleIcon(Icons.public, size: 40),
              title: const Text(website),
              trailing: const Icon(Icons.copy, size: 18, color: AppColors.muted),
              onTap: () => copy('Website', website),
            ),
          ]),
        ),
        const SizedBox(height: 24),
        const Padding(
          padding: EdgeInsets.fromLTRB(4, 0, 0, 10),
          child: Text('Questions', style: TextStyle(fontSize: 17, fontWeight: FontWeight.w700)),
        ),
        Card(
          clipBehavior: Clip.antiAlias,
          child: Column(children: [
            for (final (q, a) in _faq)
              ExpansionTile(
                title: Text(q, style: const TextStyle(fontWeight: FontWeight.w600)),
                childrenPadding: const EdgeInsets.fromLTRB(16, 0, 16, 16),
                expandedAlignment: Alignment.centerLeft,
                shape: const Border(),
                children: [Text(a, style: const TextStyle(color: Colors.black87, height: 1.4))],
              ),
          ]),
        ),
      ]),
    );
  }
}
