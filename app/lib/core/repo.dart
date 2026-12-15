import 'package:dio/dio.dart' show FormData, MultipartFile;

import '../models/models.dart';
import 'api.dart';

/// One method per API endpoint the app uses.
class Repo {
  Repo(this.api);
  final ApiClient api;

  Json _data(Json body) => (body['data'] as Map?)?.cast<String, dynamic>() ?? const {};
  List<Json> _list(Object? v) => ((v as List?) ?? const []).map((e) => (e as Map).cast<String, dynamic>()).toList();

  // auth
  Future<Json> login(String email, String password) async =>
      _data(await api.send('POST', '/auth/login/', body: {'email': email, 'password': password}, auth: false));

  Future<Json> register(Json form) async =>
      (await api.send('POST', '/auth/register-business/', body: form, auth: false));

  Future<User> me() async => User((_data(await api.get('/auth/me/'))['user'] as Map).cast<String, dynamic>());

  Future<void> logout(String refresh) => api.post('/auth/logout/', {'refresh': refresh});

  // dashboard and profile
  Future<Json> dashboard() async => _data(await api.get('/dashboard/stats/'));

  Future<({User user, Company company})> profile() async {
    final d = _data(await api.get('/company/profile/'));
    return (user: User((d['user'] as Map).cast()), company: Company((d['company'] as Map).cast()));
  }

  Future<Company> updateProfile(Json changes) async =>
      Company((_data(await api.patch('/company/profile/', changes))['company'] as Map).cast());

  // devices
  Future<List<Device>> devices() async => _list((await api.get('/devices/'))['data']).map(Device.new).toList();

  Future<({Device device, String message})> addDevice(Json form) async {
    final b = await api.post('/devices/', form);
    return (device: Device(_data(b)), message: '${b['message'] ?? ''}');
  }

  Future<String> syncDevice(String id) async => '${(await api.post('/devices/$id/sync/'))['message'] ?? 'Synced'}';

  Future<String> activateDevice(String serial) async =>
      '${(await api.post('/devices/activate/', {'serial_number': serial}))['message'] ?? 'Activated'}';

  Future<void> renameDevice(String id, String name) => api.patch('/devices/$id/', {'device_name': name});

  Future<void> deleteDevice(String id) => api.delete('/devices/$id/');

  // invoices
  Future<({List<Invoice> items, int count, bool more})> invoices(
      {int page = 1, int limit = 20, String status = '', String search = ''}) async {
    final b = await api.get('/invoices/', query: {
      'page': page,
      'limit': limit,
      if (status.isNotEmpty) 'status': status,
      if (search.isNotEmpty) 'search': search,
    });
    return (
      items: _list(b['data']).map(Invoice.new).toList(),
      count: (b['count'] as num?)?.toInt() ?? 0,
      more: b['has_more'] == true,
    );
  }

  Future<Invoice> invoice(String id) async => Invoice(_data(await api.get('/invoices/$id/')));

  Future<({Invoice invoice, String message})> createInvoice(Json body) async {
    final b = await api.post('/invoices/', body);
    return (invoice: Invoice(_data(b)), message: '${b['message'] ?? ''}');
  }

  Future<String> resync(String id) async => '${(await api.post('/invoices/$id/resync/'))['message'] ?? 'Queued'}';

  Future<String> retryAll() async => '${(await api.post('/invoices/retry-all/'))['message'] ?? 'Queued'}';

  Future<Json> receipt(String id) async => _data(await api.get('/invoices/$id/receipt/'));

  Future<({List<int> bytes, String name})> invoicePdf(Invoice inv) =>
      api.download('GET', '/invoices/${inv.id}/pdf/', fallbackName: 'invoice_${inv.number}.pdf');

  Future<({List<int> bytes, String name})> exportExcel({String? from, String? to}) => api.download(
      'POST', '/invoices/export-excel/',
      body: from == null ? const {} : {'date_range': {'start': from, 'end': to}}, fallbackName: 'invoices.xlsx');

  // catalogue, reports, VSCU
  Future<List<CatalogueItem>> items(String search) async =>
      _list((await api.get('/items/', query: {if (search.isNotEmpty) 'search': search}))['data'])
          .map(CatalogueItem.new)
          .toList();

  Future<Json> summary({String period = 'month', String? from, String? to}) async => _data(await api.get(
      '/reports/summary/',
      query: from != null ? {'from': from, 'to': to} : {'period': period}));

  // KRA TIS daily reports: X (sales since the last Z), Z (closes the day), PLU (items).
  Future<Json> xReport() async => _data(await api.get('/reports/x/'));
  Future<Json> issueZReport() async => _data(await api.post('/reports/z/'));
  Future<List<Json>> zReports() async => _list((await api.get('/reports/z/'))['data']);
  Future<Json> zReport(String id) async => _data(await api.get('/reports/z/$id/'));
  Future<Json> pluReport({required String from, required String to}) async =>
      _data(await api.get('/reports/plu/', query: {'from': from, 'to': to}));

  Future<String> vscuSync() async => '${(await api.post('/vscu/sync/'))['message'] ?? 'Synced'}';

  // notifications
  Future<({List<AppNotification> items, int unread})> notifications() async {
    final d = _data(await api.get('/notifications/list/'));
    return (
      items: _list(d['notifications']).map(AppNotification.new).toList(),
      unread: (d['unread_count'] as num?)?.toInt() ?? 0,
    );
  }

  Future<void> markRead(String id) => api.post('/notifications/$id/read/');
  Future<void> markAllRead() => api.post('/notifications/mark-all-read/');
  Future<void> deleteNotification(String id) => api.delete('/notifications/$id/delete/');
  Future<void> clearNotifications() => api.delete('/notifications/clear-all/');

  Future<Map<String, bool>> notificationSettings() async =>
      ((_data(await api.get('/notifications/settings/'))['settings'] as Map?) ?? const {})
          .map((k, v) => MapEntry('$k', v == true));

  Future<void> saveNotificationSettings(Map<String, bool> s) => api.post('/notifications/settings/', {'settings': s});

  // imports (CSV or Excel)
  Future<Json> _upload(String path, List<int> bytes, String name, bool dryRun) async => _data(await api.send('POST', path,
      query: {'dry_run': '$dryRun'}, body: FormData.fromMap({'file': MultipartFile.fromBytes(bytes, filename: name)})));

  Future<Json> importInvoices(List<int> bytes, String name, {required bool dryRun}) =>
      _upload('/invoices/import/', bytes, name, dryRun);

  Future<Json> importItems(List<int> bytes, String name, {required bool dryRun}) =>
      _upload('/items/import/', bytes, name, dryRun);

  Future<({List<int> bytes, String name})> template(String name) =>
      api.download('GET', '/templates/$name', fallbackName: 'revpay-$name');

  // developer API: keys and webhook
  Future<List<Json>> apiKeys() async => _list((await api.get('/api-keys/'))['data']);

  /// Returns the full key, shown once.
  Future<String> createApiKey(String name) async => '${_data(await api.post('/api-keys/', {'name': name}))['key']}';

  Future<void> revokeApiKey(String id) => api.delete('/api-keys/$id/');

  Future<Json> webhook() async => _data(await api.get('/webhook/'));

  Future<Json> saveWebhook(String url, {bool enabled = true, bool rotateSecret = false}) async =>
      _data(await api.send('PUT', '/webhook/', body: {'url': url, 'enabled': enabled, 'rotate_secret': rotateSecret}));

  Future<void> deleteWebhook() => api.delete('/webhook/');

  Future<String> testWebhook() async => '${(await api.post('/webhook/test/'))['message'] ?? 'Queued'}';
}
