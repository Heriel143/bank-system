import 'package:flutter/foundation.dart';

/// The gateway's address: `--dart-define=API_URL=...`, or else the local
/// stack. The Android emulator reaches the host's localhost at 10.0.2.2.
String apiUrl() {
  const fromBuild = String.fromEnvironment('API_URL');
  if (fromBuild.isNotEmpty) return fromBuild;
  if (!kIsWeb && defaultTargetPlatform == TargetPlatform.android) {
    return 'http://10.0.2.2:8090';
  }
  return 'http://localhost:8090';
}
