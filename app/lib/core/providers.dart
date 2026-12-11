import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../models/models.dart';
import 'api.dart';
import 'config.dart';
import 'repo.dart';

class SecureTokenStore implements TokenStore {
  const SecureTokenStore([this._s = const FlutterSecureStorage()]);
  final FlutterSecureStorage _s;

  @override
  Future<Tokens?> read() async {
    final a = await _s.read(key: 'access'), r = await _s.read(key: 'refresh');
    return a == null || r == null ? null : Tokens(a, r);
  }

  @override
  Future<void> write(Tokens t) async {
    await _s.write(key: 'access', value: t.access);
    await _s.write(key: 'refresh', value: t.refresh);
  }

  @override
  Future<void> clear() async {
    await _s.delete(key: 'access');
    await _s.delete(key: 'refresh');
  }
}

/// Set in main() once SharedPreferences has loaded.
final prefsProvider = Provider<SharedPreferences>((_) => throw UnimplementedError('prefsProvider'));

final tokenStoreProvider = Provider<TokenStore>((_) => const SecureTokenStore());

final apiProvider = Provider<ApiClient>((ref) {
  final prefs = ref.watch(prefsProvider);
  return ApiClient(
    baseUrl: prefs.getString('api_url') ?? defaultApiUrl,
    tokens: ref.watch(tokenStoreProvider),
    onSignedOut: () => ref.read(sessionProvider.notifier).signedOut(),
  );
});

final repoProvider = Provider<Repo>((ref) => Repo(ref.watch(apiProvider)));

/// The signed-in user (null when signed out).
final sessionProvider = AsyncNotifierProvider<Session, User?>(Session.new);

class Session extends AsyncNotifier<User?> {
  @override
  Future<User?> build() async {
    final api = ref.read(apiProvider);
    if (!await api.hasSession) return null;
    try {
      return await ref.read(repoProvider).me();
    } on ApiException catch (e) {
      if (e.unauthorized) {
        await api.signOutLocally();
        return null;
      }
      rethrow;
    }
  }

  Future<void> _start(Json data) async {
    await ref.read(apiProvider).setTokens(Tokens.fromJson((data['tokens'] as Map).cast()));
    state = AsyncData(User((data['user'] as Map).cast()));
  }

  Future<void> signIn(String email, String password) async =>
      _start(await ref.read(repoProvider).login(email.trim(), password));

  /// Registers and signs in. Returns the server's message (it says whether
  /// the device was registered with KRA).
  Future<String> register(Json form) async {
    final body = await ref.read(repoProvider).register(form);
    await _start((body['data'] as Map).cast());
    return '${body['message'] ?? ''}';
  }

  Future<void> refreshUser() async {
    state = AsyncData(await ref.read(repoProvider).me());
  }

  Future<void> signOut() async {
    final api = ref.read(apiProvider);
    final t = await api.currentTokens();
    if (t != null) {
      try {
        await ref.read(repoProvider).logout(t.refresh);
      } catch (_) {
        // Signing out on the phone matters more than telling the server.
      }
    }
    await api.signOutLocally();
  }

  void signedOut() {
    if (state.value != null) state = const AsyncData(null);
  }
}

/// Changes the server address (saved for next launch).
Future<void> setApiUrl(WidgetRef ref, String url) async {
  await ref.read(prefsProvider).setString('api_url', url.trim());
  ref.read(apiProvider).baseUrl = url;
}

// Data used on several screens; invalidate after changes.
final dashboardProvider = FutureProvider.autoDispose<Json>((ref) => ref.watch(repoProvider).dashboard());
final devicesProvider = FutureProvider.autoDispose<List<Device>>((ref) => ref.watch(repoProvider).devices());
final invoiceProvider =
    FutureProvider.autoDispose.family<Invoice, String>((ref, id) => ref.watch(repoProvider).invoice(id));
final recentInvoicesProvider = FutureProvider.autoDispose<List<Invoice>>(
    (ref) async => (await ref.watch(repoProvider).invoices(limit: 5)).items);
final notificationsProvider = FutureProvider.autoDispose((ref) => ref.watch(repoProvider).notifications());
