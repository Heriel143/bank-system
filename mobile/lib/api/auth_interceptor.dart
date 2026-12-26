import 'dart:async';

import 'package:dio/dio.dart';

import 'models.dart';
import 'token_store.dart';

/// Requests marked with this extra go out without a token: sign-in, sign-up.
const noAuth = {'auth': false};

enum RefreshResult {
  /// New tokens are in the store.
  ok,

  /// The server refused the refresh token: the customer must sign in again.
  rejected,

  /// The server couldn't be reached: the refresh token may still be good.
  failed,
}

/// Adds the access token to every request, and keeps it fresh: before a
/// request when it's about to expire, and after a 401, retrying once.
///
/// Refresh tokens rotate, and each works only once, so concurrent requests
/// share a single refresh.
class AuthInterceptor extends Interceptor {
  AuthInterceptor({required this.tokens, required this.dio, required this.refreshDio, this.onSessionExpired});

  final TokenStore tokens;

  /// The client this interceptor belongs to, to retry requests with.
  final Dio dio;

  /// A bare client, without this interceptor, for /v1/auth/refresh.
  final Dio refreshDio;

  /// Called when the refresh token is refused: the session is over.
  final void Function()? onSessionExpired;

  Future<RefreshResult>? _refreshing;

  static bool _wantsAuth(RequestOptions o) => o.extra['auth'] != false;

  @override
  Future<void> onRequest(RequestOptions options, RequestInterceptorHandler handler) async {
    if (!_wantsAuth(options)) return handler.next(options);
    if (tokens.accessExpired && await tokens.readRefreshToken() != null) {
      await refresh();
    }
    final access = tokens.accessToken;
    if (access != null) options.headers['Authorization'] = 'Bearer $access';
    handler.next(options);
  }

  @override
  Future<void> onError(DioException err, ErrorInterceptorHandler handler) async {
    final options = err.requestOptions;
    if (err.response?.statusCode != 401 || !_wantsAuth(options) || options.extra['retried'] == true) {
      return handler.next(err);
    }
    // Someone else may have refreshed while this request was out.
    final sent = options.headers['Authorization'];
    final current = tokens.accessToken;
    final result = current != null && sent != 'Bearer $current' ? RefreshResult.ok : await refresh();
    if (result != RefreshResult.ok) return handler.next(err);
    try {
      final retry = options.copyWith(
        extra: {...options.extra, 'retried': true},
        // A multipart body is a stream that can only be sent once.
        data: options.data is FormData ? (options.data as FormData).clone() : options.data,
      );
      handler.resolve(await dio.fetch<dynamic>(retry));
    } on DioException catch (e) {
      handler.next(e);
    }
  }

  /// Swaps the refresh token for new tokens. Concurrent callers share one call.
  Future<RefreshResult> refresh() {
    return _refreshing ??= _refresh().whenComplete(() => _refreshing = null);
  }

  Future<RefreshResult> _refresh() async {
    final refreshToken = await tokens.readRefreshToken();
    if (refreshToken == null) return RefreshResult.rejected;
    try {
      final res = await refreshDio.post<Map<String, dynamic>>(
        '/v1/auth/refresh',
        data: {'refresh_token': refreshToken},
      );
      final t = Tokens.fromJson(res.data!);
      await tokens.save(accessToken: t.accessToken, refreshToken: t.refreshToken, expiresIn: t.expiresIn);
      return RefreshResult.ok;
    } on DioException catch (e) {
      final status = e.response?.statusCode;
      if (status == 401 || status == 400) {
        await tokens.clear();
        onSessionExpired?.call();
        return RefreshResult.rejected;
      }
      return RefreshResult.failed;
    }
  }
}
