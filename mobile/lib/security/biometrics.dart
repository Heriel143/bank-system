import 'package:flutter/foundation.dart';
import 'package:local_auth/local_auth.dart';

/// The phone's own fingerprint (or face) check. BOT never sees the finger:
/// the phone says yes or no, and only on yes does the app read the secret
/// that signs in, or confirms a payment.
abstract class Biometrics {
  /// Whether this phone can check a fingerprint, and has one enrolled.
  Future<bool> available();

  /// Asks for the fingerprint, showing [reason]. False when the customer
  /// cancels, or it doesn't match.
  Future<bool> check(String reason);
}

/// [Biometrics] through the platform, with local_auth. Fingerprints only: no
/// falling back to the phone's own screen lock, which isn't the customer's
/// BOT PIN.
class DeviceBiometrics implements Biometrics {
  DeviceBiometrics([LocalAuthentication? auth]) : _auth = auth ?? LocalAuthentication();

  final LocalAuthentication _auth;

  @override
  Future<bool> available() async {
    if (kIsWeb) return false;
    try {
      return await _auth.canCheckBiometrics && (await _auth.getAvailableBiometrics()).isNotEmpty;
    } on Exception {
      return false;
    }
  }

  @override
  Future<bool> check(String reason) async {
    try {
      return await _auth.authenticate(localizedReason: reason, biometricOnly: true);
    } on Exception {
      return false; // locked out, no UI, not enrolled: the PIN instead
    }
  }
}
