import 'package:dio/dio.dart';

/// An error from the API, read from its `{"error": {code, message, fields}}`
/// body. Screens branch on [code] and show [fields] next to their inputs.
class ApiException implements Exception {
  const ApiException({
    required this.code,
    required this.message,
    this.status,
    this.fields = const {},
    this.fieldCodes = const {},
    this.details = const {},
  });

  /// The app couldn't reach the server at all.
  static const network = 'network';

  /// The server answered with something that isn't our error shape.
  static const unexpected = 'unexpected';

  final String code;
  final String message;
  final int? status;
  final Map<String, String> fields;

  /// Stable reasons for [fields], like phone_taken, for the app to put in
  /// the customer's language. Not every field has one.
  final Map<String, String> fieldCodes;

  /// Numbers that go with [code]: tries_left, retry_after (seconds).
  final Map<String, int> details;

  bool get isNetwork => code == network;
  bool get isNotFound => status == 404;
  bool get isUnauthenticated => status == 401;

  /// Reads the error out of whatever dio threw.
  factory ApiException.fromDio(DioException e) {
    final response = e.response;
    if (response == null) {
      return ApiException(code: network, message: e.message ?? e.type.name);
    }
    final data = response.data;
    if (data is Map && data['error'] is Map) {
      final err = data['error'] as Map;
      Map<String, String> strings(Object? m) =>
          m is Map ? {for (final e in m.entries) '${e.key}': '${e.value}'} : const {};
      return ApiException(
        code: err['code'] as String? ?? unexpected,
        message: err['message'] as String? ?? '',
        status: response.statusCode,
        fields: strings(err['fields']),
        fieldCodes: strings(err['field_codes']),
        details: {
          if (err['details'] is Map)
            for (final e in (err['details'] as Map).entries)
              if (e.value is num) '${e.key}': (e.value as num).toInt(),
        },
      );
    }
    return ApiException(code: unexpected, message: 'HTTP ${response.statusCode}', status: response.statusCode);
  }

  @override
  String toString() => 'ApiException($status $code: $message)';
}
