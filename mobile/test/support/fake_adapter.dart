import 'dart:convert';
import 'dart:typed_data';

import 'package:dio/dio.dart';

/// A request as the server would see it.
class Seen {
  Seen(this.method, this.path, this.query, this.headers, this.body);

  final String method;
  final String path;
  final Map<String, dynamic> query;
  final Map<String, dynamic> headers;
  final Uint8List body;

  String get text => utf8.decode(body, allowMalformed: true);
  Map<String, dynamic> get json => jsonDecode(text) as Map<String, dynamic>;
  String? get auth => headers['Authorization'] as String?;
}

typedef Reply = ({int status, Object? body});

/// Answers dio's requests from [handle], and remembers every one.
class FakeAdapter implements HttpClientAdapter {
  FakeAdapter(this.handle);

  final Future<Reply> Function(Seen request) handle;
  final requests = <Seen>[];

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    final chunks = <int>[];
    if (requestStream != null) {
      await for (final c in requestStream) {
        chunks.addAll(c);
      }
    }
    final seen = Seen(
      options.method,
      options.uri.path,
      options.uri.queryParameters,
      options.headers,
      Uint8List.fromList(chunks),
    );
    requests.add(seen);
    final reply = await handle(seen);
    if (reply.body case final List<int> bytes) {
      return ResponseBody.fromBytes(
        bytes,
        reply.status,
        headers: {
          Headers.contentTypeHeader: ['application/pdf'],
        },
      );
    }
    return ResponseBody.fromString(
      reply.body == null ? '' : jsonEncode(reply.body),
      reply.status,
      headers: {
        Headers.contentTypeHeader: [Headers.jsonContentType],
      },
    );
  }

  @override
  void close({bool force = false}) {}
}

Reply ok(Object? body) => (status: 200, body: body);

Reply error(int status, String code, [String message = '', Map<String, String>? fields]) => (
  status: status,
  body: {
    'error': {'code': code, 'message': message, 'fields': ?fields},
  },
);

Map<String, dynamic> tokens(String access, String refresh, {int expiresIn = 900}) => {
  'access_token': access,
  'token_type': 'Bearer',
  'expires_in': expiresIn,
  'refresh_token': refresh,
};
