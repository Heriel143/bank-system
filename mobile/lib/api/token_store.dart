import 'package:flutter_secure_storage/flutter_secure_storage.dart';

/// Where the app keeps what must survive a restart: the refresh token, and
/// the chosen language. The access token lives only in memory.
abstract class KeyValueStore {
  Future<String?> read(String key);
  Future<void> write(String key, String value);
  Future<void> delete(String key);
}

/// The platform's secure storage: the Keychain, Android's Keystore, libsecret
/// on Linux, WebCrypto-encrypted local storage on the web.
class SecureStore implements KeyValueStore {
  SecureStore([FlutterSecureStorage? storage]) : _storage = storage ?? const FlutterSecureStorage();

  final FlutterSecureStorage _storage;

  @override
  Future<String?> read(String key) => _storage.read(key: key);

  @override
  Future<void> write(String key, String value) => _storage.write(key: key, value: value);

  @override
  Future<void> delete(String key) => _storage.delete(key: key);
}

/// A store that forgets everything on restart: for tests.
class MemoryStore implements KeyValueStore {
  MemoryStore([Map<String, String>? initial]) : values = {...?initial};

  final Map<String, String> values;

  @override
  Future<String?> read(String key) async => values[key];

  @override
  Future<void> write(String key, String value) async => values[key] = value;

  @override
  Future<void> delete(String key) async => values.remove(key);
}

/// A phone BOT trusts: what the PIN screen needs to greet the customer, and
/// the device's id. Its secret stays in the store.
class TrustedDevice {
  const TrustedDevice({required this.id, this.firstName = '', this.lastName = ''});

  final String id;
  final String firstName, lastName;

  String get fullName => '$firstName $lastName'.trim();
}

/// The customer's tokens: the access token in memory, with when it expires,
/// and the refresh token in [store].
class TokenStore {
  TokenStore(this.store, {DateTime Function()? clock}) : _now = clock ?? DateTime.now;

  static const refreshKey = 'refresh_token';
  static const deviceIdKey = 'device_id';
  static const deviceSecretKey = 'device_secret';
  static const firstNameKey = 'device_first_name';
  static const lastNameKey = 'device_last_name';
  static const biometricKey = 'biometric_secret';

  final KeyValueStore store;
  final DateTime Function() _now;

  String? _access;
  DateTime? _expiresAt;

  String? get accessToken => _access;

  /// Whether the access token is missing or about to expire: refresh first
  /// rather than send a request that will come back 401.
  bool get accessExpired =>
      _access == null || _expiresAt == null || _now().isAfter(_expiresAt!.subtract(const Duration(seconds: 30)));

  Future<String?> readRefreshToken() => store.read(refreshKey);

  Future<void> save({required String accessToken, required String refreshToken, required Duration expiresIn}) async {
    _access = accessToken;
    _expiresAt = _now().add(expiresIn);
    await store.write(refreshKey, refreshToken);
  }

  Future<void> clear() async {
    _access = null;
    _expiresAt = null;
    await store.delete(refreshKey);
  }

  /// This phone, if BOT trusts it.
  Future<TrustedDevice?> readDevice() async {
    final id = await store.read(deviceIdKey);
    if (id == null || await store.read(deviceSecretKey) == null) return null;
    return TrustedDevice(
      id: id,
      firstName: await store.read(firstNameKey) ?? '',
      lastName: await store.read(lastNameKey) ?? '',
    );
  }

  Future<String?> readDeviceSecret() => store.read(deviceSecretKey);

  Future<void> saveDevice(String id, String secret) async {
    await store.write(deviceIdKey, id);
    await store.write(deviceSecretKey, secret);
  }

  /// The fingerprint secret: read only after the phone checked the finger.
  Future<String?> readBiometricSecret() => store.read(biometricKey);

  Future<void> saveBiometricSecret(String secret) => store.write(biometricKey, secret);

  Future<void> clearBiometric() => store.delete(biometricKey);

  /// The name the PIN screen greets.
  Future<void> saveName(String firstName, String lastName) async {
    await store.write(firstNameKey, firstName);
    await store.write(lastNameKey, lastName);
  }

  /// BOT no longer trusts this phone: the phone check comes next.
  Future<void> clearDevice() async {
    for (final k in [deviceIdKey, deviceSecretKey, firstNameKey, lastNameKey, biometricKey]) {
      await store.delete(k);
    }
  }
}
