import 'dart:async';

import 'package:dio/dio.dart';

/// An error from the API, with a message fit to show the user.
class ApiException implements Exception {
  ApiException(this.message, {this.status, this.code, this.fields = const {}});

  final String message;
  final int? status;
  final String? code;
  final Map<String, String> fields;

  bool get unauthorized => status == 401;

  @override
  String toString() => message;

  static ApiException from(Object error) {
    if (error is ApiException) return error;
    if (error is DioException) {
      final res = error.response;
      final body = res?.data;
      if (body is Map) {
        final fields = <String, String>{};
        final f = body['fields'];
        if (f is Map) f.forEach((k, v) => fields['$k'] = '$v');
        return ApiException('${body['error'] ?? body['message'] ?? 'Request failed'}',
            status: res?.statusCode, code: body['code'] as String?, fields: fields);
      }
      switch (error.type) {
        case DioExceptionType.connectionTimeout:
        case DioExceptionType.sendTimeout:
        case DioExceptionType.receiveTimeout:
          return ApiException('The server took too long to answer. Check your connection and try again.');
        case DioExceptionType.connectionError:
          return ApiException('Cannot reach the server. Check your internet connection.');
        default:
          return ApiException('Request failed (${res?.statusCode ?? 'no response'}).', status: res?.statusCode);
      }
    }
    return ApiException('Something went wrong: $error');
  }
}

class Tokens {
  const Tokens(this.access, this.refresh);
  final String access;
  final String refresh;

  factory Tokens.fromJson(Map<String, dynamic> j) => Tokens(j['access'] as String, j['refresh'] as String);
}

/// Where tokens live between launches (secure storage in the app).
abstract class TokenStore {
  Future<Tokens?> read();
  Future<void> write(Tokens tokens);
  Future<void> clear();
}

/// HTTP client for /api/mobile/. Adds the access token, and on a 401
/// refreshes it once (one refresh at a time) and repeats the request.
class ApiClient {
  ApiClient({required String baseUrl, required this.tokens, this.onSignedOut, Dio? dio})
      : _dio = dio ?? Dio() {
    this.baseUrl = baseUrl;
    _dio.options
      ..connectTimeout = const Duration(seconds: 15)
      ..receiveTimeout = const Duration(seconds: 60)
      ..headers['Accept'] = 'application/json';
    _dio.interceptors.add(InterceptorsWrapper(
      onRequest: (options, handler) async {
        if (options.extra['auth'] != false) {
          final t = _cached ?? await tokens.read();
          _cached = t;
          if (t != null) options.headers['Authorization'] = 'Bearer ${t.access}';
        }
        handler.next(options);
      },
      onError: (error, handler) async {
        final req = error.requestOptions;
        if (error.response?.statusCode == 401 && req.extra['auth'] != false && req.extra['retried'] != true) {
          try {
            final fresh = await _refresh();
            req.extra['retried'] = true;
            req.headers['Authorization'] = 'Bearer ${fresh.access}';
            return handler.resolve(await _dio.fetch(req));
          } catch (_) {
            await signOutLocally();
          }
        }
        handler.next(error);
      },
    ));
  }

  final Dio _dio;
  final TokenStore tokens;

  /// Called when the session ends (refresh failed or sign-out).
  final void Function()? onSignedOut;
  Tokens? _cached;
  Completer<Tokens>? _refreshing;

  String get baseUrl => _dio.options.baseUrl;
  set baseUrl(String url) {
    var u = url.trim();
    while (u.endsWith('/')) {
      u = u.substring(0, u.length - 1);
    }
    _dio.options.baseUrl = '$u/api/mobile';
  }

  Future<Tokens> _refresh() {
    final running = _refreshing;
    if (running != null) return running.future;
    final c = _refreshing = Completer<Tokens>();
    () async {
      try {
        final current = _cached ?? await tokens.read();
        if (current == null) throw ApiException('Not signed in', status: 401);
        final res = await _dio.post<Map<String, dynamic>>('/auth/refresh/',
            data: {'refresh': current.refresh}, options: Options(extra: {'auth': false}));
        final t = Tokens.fromJson((res.data!['data'] as Map<String, dynamic>)['tokens'] as Map<String, dynamic>);
        await setTokens(t);
        c.complete(t);
      } catch (e) {
        c.completeError(e);
      } finally {
        _refreshing = null;
      }
    }();
    return c.future;
  }

  Future<void> setTokens(Tokens t) async {
    _cached = t;
    await tokens.write(t);
  }

  Future<void> signOutLocally() async {
    _cached = null;
    await tokens.clear();
    onSignedOut?.call();
  }

  Future<bool> get hasSession async => (_cached ?? await tokens.read()) != null;

  Future<Tokens?> currentTokens() async => _cached ?? await tokens.read();

  /// Sends a request and returns the decoded JSON body.
  Future<Map<String, dynamic>> send(String method, String path,
      {Object? body, Map<String, dynamic>? query, bool auth = true}) async {
    try {
      final res = await _dio.request<Map<String, dynamic>>(path,
          data: body, queryParameters: query, options: Options(method: method, extra: {'auth': auth}));
      return res.data ?? const {};
    } catch (e) {
      throw ApiException.from(e);
    }
  }

  Future<Map<String, dynamic>> get(String path, {Map<String, dynamic>? query}) => send('GET', path, query: query);
  Future<Map<String, dynamic>> post(String path, [Object? body, bool auth = true]) =>
      send('POST', path, body: body ?? const {}, auth: auth);
  Future<Map<String, dynamic>> patch(String path, Object body) => send('PATCH', path, body: body);
  Future<Map<String, dynamic>> delete(String path) => send('DELETE', path);

  /// Downloads a file (PDF, spreadsheet); returns bytes and the file name.
  Future<({List<int> bytes, String name})> download(String method, String path,
      {Object? body, required String fallbackName}) async {
    try {
      final res = await _dio.request<List<int>>(path,
          data: body, options: Options(method: method, responseType: ResponseType.bytes));
      final cd = res.headers.value('content-disposition') ?? '';
      final m = RegExp(r'filename="?([^";]+)"?').firstMatch(cd);
      return (bytes: res.data ?? const <int>[], name: m?.group(1) ?? fallbackName);
    } on DioException catch (e) {
      // Error bodies arrive as bytes here; decode them for the message.
      final data = e.response?.data;
      if (data is List<int>) {
        try {
          final text = String.fromCharCodes(data);
          final m = RegExp(r'"error"\s*:\s*"([^"]+)"').firstMatch(text);
          if (m != null) throw ApiException(m.group(1)!, status: e.response?.statusCode);
        } on ApiException {
          rethrow;
        } catch (_) {}
      }
      throw ApiException.from(e);
    }
  }

  /// Checks a server address answers as a Revpay API.
  Future<bool> ping(String url) async {
    try {
      var u = url.trim();
      while (u.endsWith('/')) {
        u = u.substring(0, u.length - 1);
      }
      final res = await Dio(BaseOptions(connectTimeout: const Duration(seconds: 6), receiveTimeout: const Duration(seconds: 6)))
          .get<Map<String, dynamic>>('$u/health');
      return res.data?['status'] == 'healthy';
    } catch (_) {
      return false;
    }
  }
}
