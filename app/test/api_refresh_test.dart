import 'dart:convert';

import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:revpay_connect/core/api.dart';

class MemoryTokens implements TokenStore {
  MemoryTokens(this.t);
  Tokens? t;
  @override
  Future<Tokens?> read() async => t;
  @override
  Future<void> write(Tokens tokens) async => t = tokens;
  @override
  Future<void> clear() async => t = null;
}

/// Fake server: only the access token "fresh" is accepted.
class FakeAdapter implements HttpClientAdapter {
  int refreshCalls = 0;
  bool refreshWorks = true;

  ResponseBody _json(int status, Object body) => ResponseBody.fromString(jsonEncode(body), status,
      headers: {Headers.contentTypeHeader: [Headers.jsonContentType]});

  @override
  Future<ResponseBody> fetch(RequestOptions o, Stream<List<int>>? requestStream, Future<void>? cancelFuture) async {
    if (o.path.endsWith('/auth/refresh/')) {
      refreshCalls++;
      await Future<void>.delayed(const Duration(milliseconds: 20));
      if (!refreshWorks) return _json(401, {'success': false, 'error': 'Token is invalid or expired', 'code': 'token_not_valid'});
      return _json(200, {'success': true, 'data': {'tokens': {'access': 'fresh', 'refresh': 'r2'}}});
    }
    if (o.headers['Authorization'] != 'Bearer fresh') {
      return _json(401, {'success': false, 'error': 'Authentication credentials were not provided.', 'code': 'not_authenticated'});
    }
    return _json(200, {'success': true, 'data': {'path': o.uri.toString()}});
  }

  @override
  void close({bool force = false}) {}
}

void main() {
  test('expired access token is refreshed once for parallel requests', () async {
    final store = MemoryTokens(const Tokens('stale', 'r1'));
    final adapter = FakeAdapter();
    final api = ApiClient(baseUrl: 'http://test', tokens: store, dio: Dio()..httpClientAdapter = adapter);
    final results = await Future.wait([api.get('/a/'), api.get('/b/'), api.get('/c/')]);
    expect(results.map((r) => (r['data'] as Map)['path']).toList(), ['http://test/api/mobile/a/', 'http://test/api/mobile/b/', 'http://test/api/mobile/c/']);
    expect(adapter.refreshCalls, 1);
    expect(store.t!.refresh, 'r2');
  });

  test('failed refresh signs out and surfaces the error', () async {
    var signedOut = false;
    final store = MemoryTokens(const Tokens('stale', 'r1'));
    final adapter = FakeAdapter()..refreshWorks = false;
    final api = ApiClient(
        baseUrl: 'http://test/', tokens: store, onSignedOut: () => signedOut = true, dio: Dio()..httpClientAdapter = adapter);
    await expectLater(api.get('/a/'), throwsA(isA<ApiException>().having((e) => e.unauthorized, 'unauthorized', true)));
    expect(signedOut, true);
    expect(store.t, isNull);
  });

  test('field errors come through', () {
    final e = ApiException.from(DioException(
      requestOptions: RequestOptions(),
      response: Response(requestOptions: RequestOptions(), statusCode: 400, data: {
        'success': false,
        'error': 'Please correct the highlighted fields.',
        'fields': {'tin': 'Invalid KRA PIN'},
      }),
    ));
    expect(e.message, 'Please correct the highlighted fields.');
    expect(e.fields['tin'], 'Invalid KRA PIN');
  });
}
