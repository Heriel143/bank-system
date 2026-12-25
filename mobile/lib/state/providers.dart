import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../api/bank_api.dart';
import '../api/models.dart';
import '../api/token_store.dart';
export '../api/token_store.dart' show TrustedDevice;
import '../config.dart';
import '../security/biometrics.dart';
import '../util/save_file.dart';

/// Where tokens and settings are kept. Tests override it with a [MemoryStore].
final storeProvider = Provider<KeyValueStore>((ref) => SecureStore());

/// The session: whether someone is signed in. The router listens to it.
final sessionProvider = Provider<Session>((ref) {
  final session = Session();
  ref.onDispose(session.dispose);
  return session;
});

final apiProvider = Provider<BankApi>((ref) {
  final session = ref.watch(sessionProvider);
  return HttpBankApi(
    baseUrl: apiUrl(),
    tokens: TokenStore(ref.watch(storeProvider)),
    onSessionExpired: session.expired,
  );
});

enum SessionState { unknown, signedOut, signedIn }

/// Whether the customer is signed in, as the router needs to know it, and
/// whether this phone is one BOT trusts: then signing in takes only the PIN.
class Session extends ChangeNotifier {
  SessionState _state = SessionState.unknown;
  TrustedDevice? _device;

  /// Set when the server ended the session, rather than the customer.
  bool expiredByServer = false;

  SessionState get state => _state;
  TrustedDevice? get device => _device;

  void _set(SessionState s) {
    if (s == _state) return;
    _state = s;
    notifyListeners();
  }

  /// Decides, at start-up, from what survived the last run. On a trusted
  /// phone every start asks for the PIN, so whatever session survived ends.
  Future<void> restore(BankApi api) async {
    _device = await api.trustedDevice();
    if (_device != null) {
      if (await api.hasSession()) await api.logout();
      _set(SessionState.signedOut);
      return;
    }
    _set(await api.hasSession() ? SessionState.signedIn : SessionState.signedOut);
  }

  /// Signed in, perhaps on a phone BOT trusts from now on.
  Future<void> signedInWith(BankApi api) async {
    _device = await api.trustedDevice();
    signedIn();
  }

  void signedIn() {
    expiredByServer = false;
    _set(SessionState.signedIn);
  }

  /// Signed out: on a trusted phone, the PIN screen comes next.
  void signedOut() => _set(SessionState.signedOut);

  /// This phone is no longer trusted: the phone check comes next.
  void forgotDevice() {
    _device = null;
    notifyListeners();
  }

  /// The refresh token was refused: sign in again.
  void expired() {
    expiredByServer = true;
    _set(SessionState.signedOut);
  }
}

/// The app's language, kept between runs.
final localeProvider = NotifierProvider<LocaleController, Locale>(LocaleController.new);

class LocaleController extends Notifier<Locale> {
  static const key = 'locale';
  static const supported = [Locale('en'), Locale('sw')];

  @override
  Locale build() => const Locale('en');

  Future<void> load() async {
    final code = await ref.read(storeProvider).read(key);
    if (code != null && supported.any((l) => l.languageCode == code)) {
      state = Locale(code);
    }
  }

  Future<void> set(Locale locale) async {
    state = locale;
    await ref.read(storeProvider).write(key, locale.languageCode);
  }
}

/// Light, dark, or as the phone is set: kept between runs, like the language.
final themeModeProvider = NotifierProvider<ThemeModeController, ThemeMode>(ThemeModeController.new);

class ThemeModeController extends Notifier<ThemeMode> {
  static const key = 'theme_mode';

  @override
  ThemeMode build() => ThemeMode.system;

  Future<void> load() async {
    final name = await ref.read(storeProvider).read(key);
    state = ThemeMode.values.firstWhere((m) => m.name == name, orElse: () => ThemeMode.system);
  }

  Future<void> set(ThemeMode mode) async {
    state = mode;
    await ref.read(storeProvider).write(key, mode.name);
  }
}

// The data screens show. Each is fetched when a screen first asks, and
// fetched again when invalidated.

final customerProvider = FutureProvider.autoDispose<Customer?>((ref) => ref.watch(apiProvider).me());

final branchesProvider = FutureProvider.autoDispose<List<Branch>>((ref) => ref.watch(apiProvider).branches());

final documentsProvider = FutureProvider.autoDispose<List<KycDocument>>((ref) => ref.watch(apiProvider).documents());

final productsProvider = FutureProvider.autoDispose<List<Product>>((ref) => ref.watch(apiProvider).products());

final accountsProvider = FutureProvider.autoDispose<List<Account>>((ref) => ref.watch(apiProvider).accounts());

final accountProvider = FutureProvider.autoDispose.family<Account, String>(
  (ref, id) => ref.watch(apiProvider).account(id),
);

final beneficiariesProvider = FutureProvider.autoDispose<List<Beneficiary>>(
  (ref) => ref.watch(apiProvider).beneficiaries(),
);

final chargesProvider = FutureProvider.autoDispose.family<List<Charge>, String>(
  (ref, accountId) => ref.watch(apiProvider).charges(accountId),
);

/// An account's statement for a month (YYYY-MM).
final statementProvider = FutureProvider.autoDispose.family<Statement, ({String accountId, String month})>(
  (ref, key) => ref.watch(apiProvider).statement(key.accountId, key.month),
);

final loanProductsProvider = FutureProvider.autoDispose<List<LoanProduct>>(
  (ref) => ref.watch(apiProvider).loanProducts(),
);

/// What a loan would cost: the quote behind an application.
final loanQuoteProvider = FutureProvider.autoDispose.family<LoanQuote, ({String productId, int amount, int term})>(
  (ref, k) => ref.watch(apiProvider).loanQuote(k.productId, k.amount, k.term),
);

/// The customer's applications and loans, in brief.
final myLoansProvider = FutureProvider.autoDispose<MyLoans>((ref) => ref.watch(apiProvider).myLoans());

/// A loan with its schedule.
final loanProvider = FutureProvider.autoDispose.family<Loan, String>((ref, id) => ref.watch(apiProvider).loan(id));

/// How the app hands a downloaded file to the customer. Tests replace it.
final fileSaverProvider = Provider<FileSaver>((ref) => const PlatformFileSaver());

/// The account Home shows, and the Statement tab: the customer's choice, or
/// their first account while they haven't made one.
final chosenAccountProvider = NotifierProvider<ChosenAccount, String?>(ChosenAccount.new);

class ChosenAccount extends Notifier<String?> {
  @override
  String? build() => null;

  void choose(String accountId) => state = accountId;
}

/// An account's latest few entries, for Home.
final recentActivityProvider = FutureProvider.autoDispose.family<List<Entry>, String>(
  (ref, accountId) async => (await ref.watch(apiProvider).history(accountId, limit: 4)).entries,
);

/// The account [chosen] names, or the first: what Home and the Statement tab show.
Account? pickAccount(List<Account> accounts, String? chosen) {
  if (accounts.isEmpty) return null;
  return accounts.firstWhere((a) => a.id == chosen, orElse: () => accounts.first);
}

/// The phone's fingerprint check. Tests override it with a fake.
final biometricsProvider = Provider<Biometrics>((ref) => DeviceBiometrics());

/// Whether this phone can use a fingerprint, and whether BOT's fingerprint
/// sign-in is on here.
final biometricStateProvider = FutureProvider.autoDispose<({bool available, bool on})>(
  (ref) => fingerprintState(ref.watch(biometricsProvider), ref.watch(apiProvider)),
);

/// The same, asked once: for a screen that only needs it when it opens.
Future<({bool available, bool on})> fingerprintState(Biometrics biometrics, BankApi api) async {
  final available = await biometrics.available();
  final on = available && await api.biometricOn();
  return (available: available, on: on);
}

/// The customer's trusted phones.
final phonesProvider = FutureProvider.autoDispose<List<TrustedPhone>>((ref) => ref.watch(apiProvider).phones());

/// What's unread behind the bell.
final unreadNoticesProvider = FutureProvider.autoDispose<int>((ref) => ref.watch(apiProvider).unreadNotices());

/// The banks and wallets on TIPS, and the billers: the outside world.
final institutionsProvider = FutureProvider.autoDispose<List<Institution>>(
  (ref) => ref.watch(apiProvider).institutions(),
);

final billersProvider = FutureProvider.autoDispose<List<Biller>>((ref) => ref.watch(apiProvider).billers());

/// An account's daily limits, by channel.
final limitsProvider = FutureProvider.autoDispose.family<List<DailyLimit>, String>(
  (ref, accountId) => ref.watch(apiProvider).limits(accountId),
);

/// Whether Scan QR may use the camera: tests have none.
final cameraScannerProvider = Provider<bool>((_) => true);

/// The customer's cash codes.
final cardsProvider = FutureProvider.autoDispose<List<BankCard>>((ref) => ref.watch(apiProvider).cards());
final cardProvider = FutureProvider.autoDispose.family<CardView, String>((ref, id) => ref.watch(apiProvider).card(id));
final withdrawalsProvider = FutureProvider.autoDispose<List<Withdrawal>>((ref) => ref.watch(apiProvider).withdrawals());

/// Agents and ATMs, by what's searched for.
final agentsProvider = FutureProvider.autoDispose.family<List<CashAgent>, String>(
  (ref, q) => ref.watch(apiProvider).agents(q),
);

/// The customer's standing orders, and one with its runs.
final standingOrdersProvider = FutureProvider.autoDispose<List<StandingOrder>>(
  (ref) => ref.watch(apiProvider).standingOrders(),
);
final standingOrderProvider = FutureProvider.autoDispose.family<StandingOrder, String>(
  (ref, id) => ref.watch(apiProvider).standingOrder(id),
);

/// Money asked for, by the customer and of them.
final moneyRequestsProvider = FutureProvider.autoDispose<List<MoneyRequest>>(
  (ref) => ref.watch(apiProvider).moneyRequests(),
);

final moneyRequestProvider = FutureProvider.autoDispose.family<MoneyRequest, String>(
  (ref, id) => ref.watch(apiProvider).moneyRequest(id),
);

/// A payment's receipt.
final paymentProvider = FutureProvider.autoDispose.family<Payment, String>(
  (ref, id) => ref.watch(apiProvider).payment(id),
);
