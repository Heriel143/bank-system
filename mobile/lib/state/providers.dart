import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../api/bank_api.dart';
import '../api/models.dart';
import '../api/token_store.dart';
import '../config.dart';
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

/// Whether the customer is signed in, as the router needs to know it.
class Session extends ChangeNotifier {
  SessionState _state = SessionState.unknown;

  /// Set when the server ended the session, rather than the customer.
  bool expiredByServer = false;

  SessionState get state => _state;

  void _set(SessionState s) {
    if (s == _state) return;
    _state = s;
    notifyListeners();
  }

  /// Decides, at start-up, from what survived the last run.
  Future<void> restore(BankApi api) async {
    _set(await api.hasSession() ? SessionState.signedIn : SessionState.signedOut);
  }

  void signedIn() {
    expiredByServer = false;
    _set(SessionState.signedIn);
  }

  void signedOut() => _set(SessionState.signedOut);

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
