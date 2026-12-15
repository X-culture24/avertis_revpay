import '../core/format.dart';

typedef Json = Map<String, dynamic>;

String _s(Object? v) => v == null ? '' : '$v';

class Company {
  Company(this.j);
  final Json j;
  String get id => _s(j['id']);
  String get name => _s(j['company_name']);
  String get tin => _s(j['tin']);
  String get contactPerson => _s(j['contact_person']);
  String get email => _s(j['contact_email']);
  String get phone => _s(j['contact_phone']);
  String get address => _s(j['business_address']);
  String get businessType => _s(j['business_type']);
  String get status => _s(j['status']);
  bool get sandbox => j['is_sandbox'] == true;
}

class User {
  User(this.j);
  final Json j;
  int get id => (j['id'] as num?)?.toInt() ?? 0;
  String get email => _s(j['email']);
  String get fullName => _s(j['full_name']).isEmpty ? email.split('@').first : _s(j['full_name']);
  String get initials {
    final parts = fullName.split(RegExp(r'\s+')).where((p) => p.isNotEmpty).toList();
    if (parts.isEmpty) return '?';
    return (parts.first[0] + (parts.length > 1 ? parts.last[0] : '')).toUpperCase();
  }

  Company? get company => j['company'] is Map ? Company((j['company'] as Map).cast<String, dynamic>()) : null;
}

class Device {
  Device(this.j);
  final Json j;
  String get id => _s(j['id']);
  String get serial => _s(j['serial_number']);
  String get name => _s(j['device_name']);
  String get type => _s(j['device_type']); // oscu | vscu
  String get status => _s(j['status']);
  bool get certified => j['is_certified'] == true;
  bool get hasKey => j['has_cmc_key'] == true;
  bool get realTimeReady => j['real_time_ready'] == true;
  bool get batchReady => j['batch_ready'] == true;
  String get branch => _s(j['bhf_id']);
  String get posVersion => _s(j['pos_version']);
  DateTime? get lastSync => parseDate(j['last_sync']);
  bool get active => status == 'active';
  String get typeLabel => type == 'vscu' ? 'VSCU · virtual' : 'OSCU · online';
}

class InvoiceItem {
  InvoiceItem(this.j);
  final Json j;
  String get code => _s(j['item_code']);
  String get name => _s(j['item_name']);
  double get quantity => toDouble(j['quantity']);
  double get unitPrice => toDouble(j['unit_price']);
  double get taxRate => toDouble(j['tax_rate']);
  double get taxAmount => toDouble(j['tax_amount']);
  double get lineTotal => toDouble(j['line_total']);
  String get taxType => _s(j['tax_type']);
  String get unit => _s(j['unit_of_measure']);
}

/// Invoice statuses as the API sends them.
enum InvoiceStatus {
  pending('Pending'),
  sent('Sent'),
  confirmed('Approved'),
  retry('Retrying'),
  failed('Failed');

  const InvoiceStatus(this.label);
  final String label;

  static InvoiceStatus of(String s) =>
      InvoiceStatus.values.firstWhere((v) => v.name == s, orElse: () => InvoiceStatus.pending);
}

class Invoice {
  Invoice(this.j);
  final Json j;
  String get id => _s(j['id']);
  String get number => _s(j['invoice_no']);
  String get receiptNo => _s(j['receipt_no']);
  String get customerName => _s(j['customer_name']);
  String get customerTin => _s(j['customer_tin']);
  String get customerLabel => customerName.isEmpty ? (isReverse ? 'Seller' : 'Walk-in customer') : customerName;
  double get total => toDouble(j['total_amount']);
  double get tax => toDouble(j['tax_amount']);
  String get currency => _s(j['currency']).isEmpty ? 'KES' : _s(j['currency']);
  String get paymentType => _s(j['payment_type']);
  String get transactionType => _s(j['transaction_type']);
  bool get isCopy => j['is_copy'] == true;
  InvoiceStatus get status => InvoiceStatus.of(_s(j['status']));
  String get error => _s(j['error_message']);
  int get retryCount => (j['retry_count'] as num?)?.toInt() ?? 0;
  String get qrData => _s(j['qr_code_data']);
  String get internalData => _s(j['internal_data']);
  String get signature => _s(j['receipt_signature']);
  String get mode => _s(j['integration_mode']);
  DateTime? get createdAt => parseDate(j['created_at']);
  DateTime? get transactionDate => parseDate(j['transaction_date']);
  DateTime? get syncedAt => parseDate(j['synced_at']);
  List<InvoiceItem> get items =>
      ((j['items'] as List?) ?? const []).map((e) => InvoiceItem((e as Map).cast<String, dynamic>())).toList();
  bool get canResync => status == InvoiceStatus.failed || status == InvoiceStatus.retry || status == InvoiceStatus.pending;

  /// A credit note (KRA receipt type R) reverses all or part of a sale.
  bool get isCreditNote => j['is_credit_note'] == true || transactionType == 'refund';
  String get originalInvoiceId => _s(j['original_invoice_id']);
  String get originalNumber => _s(j['original_receipt_no']);
  String get refundReason => _s(j['refund_reason']);
  bool get canCredit => status == InvoiceStatus.confirmed && !isCreditNote && !isReverse;
  String get kind => isCreditNote ? 'Credit note' : (isReverse ? 'Reverse invoice' : 'Invoice');

  /// A reverse invoice: the business issues the invoice for a purchase from a
  /// seller who cannot (a farmer, say); KRA records it as a purchase.
  bool get isReverse => j['is_reverse_invoice'] == true || transactionType == 'purchase';
  String get supplierInvoiceNo => _s(j['supplier_invoice_no']);

  /// KRA's CU invoice number: SCU ID / receipt number.
  String get cuInvoiceNo => _s(j['cu_invoice_no']).isNotEmpty ? _s(j['cu_invoice_no']) : receiptNo;

  /// The short end of the invoice number (SERIAL-DATE-NNNNNN), for lists.
  String get shortNumber {
    final parts = number.split('-');
    return parts.length >= 2 ? '#${parts.last}' : number;
  }
}

class CatalogueItem {
  CatalogueItem(this.j);
  final Json j;
  String get code => _s(j['item_code']);
  String get name => _s(j['item_name']);
  String get taxType => _s(j['tax_type']);
  double? get price => j['default_price'] == null ? null : toDouble(j['default_price']);
  String get unit => _s(j['unit_of_measure']);
  String get category => _s(j['category']);
}

class AppNotification {
  AppNotification(this.j);
  final Json j;
  String get id => _s(j['id']);
  String get title => _s(j['title']);
  String get message => _s(j['message']);
  bool get read => j['read'] == true;
  String get priority => _s(j['priority']);
  DateTime? get time => parseDate(j['timestamp']);
}

/// KRA tax types (code class 04) and their rates in percent.
const taxTypes = <String, (String, double)>{
  'A': ('Exempt', 0),
  'B': ('VAT 16%', 16),
  'C': ('Zero rated 0%', 0),
  'D': ('Non-VAT', 0),
  'E': ('VAT 8%', 8),
};

/// Standard-rated VAT, the usual choice.
const defaultTaxType = 'B';

const paymentTypes = <String, String>{
  'CASH': 'Cash',
  'MOBILE': 'Mobile money',
  'CARD': 'Card',
  'BANK': 'Bank',
  'CREDIT': 'Credit',
  'OTHER': 'Other',
};

/// Payment labels, including the ones only the API sends.
String paymentLabel(String code) => paymentTypes[code] ?? (code == 'CASH_CREDIT' ? 'Cash and credit' : code);

/// KRA's credit note reasons (code class 32).
const refundReasons = <String, String>{
  '06': 'Refund (goods returned)',
  '01': 'Missing quantity',
  '02': 'Missing data',
  '03': 'Damaged',
  '04': 'Wasted',
  '05': 'Raw material shortage',
};

/// Reason names, including codes used before the app followed KRA's list.
String refundReasonLabel(String code) =>
    refundReasons[code] ??
    const {
      '07': 'Wrong customer PIN',
      '08': 'Wrong customer name',
      '09': 'Wrong amount or price',
      '10': 'Wrong quantity',
      '11': 'Wrong item',
      '12': 'Wrong tax type',
      '13': 'Other',
    }[code] ??
    code;

const units = <String>['PCS', 'KG', 'LTR', 'MTR', 'BOX', 'PACK'];
