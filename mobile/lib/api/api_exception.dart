import 'package:dio/dio.dart';

/// An error from the API, read from its `{"error": {code, message, fields}}`
/// body. Screens branch on [code] and show [fields] next to their inputs.
class ApiException implements Exception {
  const ApiException({required this.code, required this.message, this.status, this.fields = const {}});

  /// The app couldn't reach the server at all.
  static const network = 'network';

  /// The server answered with something that isn't our error shape.
  static const unexpected = 'unexpected';

  final String code;
  final String message;
  final int? status;
  final Map<String, String> fields;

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
      final fields = err['fields'];
      return ApiException(
        code: err['code'] as String? ?? unexpected,
        message: err['message'] as String? ?? '',
        status: response.statusCode,
        fields: fields is Map ? {for (final e in fields.entries) '${e.key}': '${e.value}'} : const {},
      );
    }
    return ApiException(code: unexpected, message: 'HTTP ${response.statusCode}', status: response.statusCode);
  }

  @override
  String toString() => 'ApiException($status $code: $message)';
}
