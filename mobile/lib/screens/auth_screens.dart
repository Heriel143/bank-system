import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../api/api_exception.dart';
import '../state/providers.dart';
import '../util/validation.dart';
import '../widgets/common.dart';

/// A menu in the app bar to switch between English and Kiswahili.
class LanguageMenu extends ConsumerWidget {
  const LanguageMenu({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final current = ref.watch(localeProvider).languageCode;
    return PopupMenuButton<String>(
      key: const Key('language-menu'),
      icon: const Icon(Icons.translate),
      tooltip: l.language,
      initialValue: current,
      onSelected: (code) => ref.read(localeProvider.notifier).set(Locale(code)),
      itemBuilder: (_) => [
        PopupMenuItem(value: 'en', child: Text(l.english)),
        PopupMenuItem(value: 'sw', child: Text(l.swahili)),
      ],
    );
  }
}

class WelcomeScreen extends ConsumerWidget {
  const WelcomeScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final expired = ref.watch(sessionProvider).expiredByServer;
    return Scaffold(
      appBar: AppBar(actions: const [LanguageMenu()]),
      body: SafeArea(
        child: FormWidth(
          child: Padding(
            padding: const EdgeInsets.all(24),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                const Spacer(),
                Icon(Icons.landscape_rounded, size: 72, color: theme.colorScheme.primary),
                const SizedBox(height: 16),
                Text(
                  l.appName,
                  textAlign: TextAlign.center,
                  style: theme.textTheme.headlineLarge?.copyWith(
                    color: theme.colorScheme.primary,
                    fontWeight: FontWeight.w700,
                  ),
                ),
                const SizedBox(height: 8),
                Text(l.tagline, textAlign: TextAlign.center, style: theme.textTheme.titleMedium),
                const SizedBox(height: 24),
                Text(l.welcomeBody, textAlign: TextAlign.center, style: theme.textTheme.bodyLarge),
                if (expired) ...[
                  const SizedBox(height: 16),
                  Text(
                    l.sessionExpired,
                    textAlign: TextAlign.center,
                    style: TextStyle(color: theme.colorScheme.error),
                  ),
                ],
                const Spacer(flex: 2),
                BusyButton(label: l.createAccount, onPressed: () => context.push('/register')),
                const SizedBox(height: 12),
                OutlinedButton(
                  onPressed: () => context.push('/sign-in'),
                  style: OutlinedButton.styleFrom(minimumSize: const Size.fromHeight(52)),
                  child: Text(l.signIn),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

/// Sign-up and sign-in share a screen: an email, a password, and for
/// sign-up, the password again.
class CredentialsScreen extends ConsumerStatefulWidget {
  const CredentialsScreen({super.key, required this.signUp});

  final bool signUp;

  @override
  ConsumerState<CredentialsScreen> createState() => _CredentialsScreenState();
}

class _CredentialsScreenState extends ConsumerState<CredentialsScreen> {
  final _form = GlobalKey<FormState>();
  final _email = TextEditingController();
  final _password = TextEditingController();
  final _confirm = TextEditingController();
  bool _busy = false;

  /// After the first try, fields check themselves as the customer types.
  bool _submitted = false;
  bool _obscure = true;
  String? _error;
  Map<String, String> _fieldErrors = const {};

  @override
  void dispose() {
    _email.dispose();
    _password.dispose();
    _confirm.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    setState(() {
      _submitted = true;
      _error = null;
      _fieldErrors = const {};
    });
    if (!_form.currentState!.validate()) return;
    final l = context.l10n;
    final api = ref.read(apiProvider);
    final email = _email.text.trim();
    setState(() => _busy = true);
    try {
      if (widget.signUp) await api.register(email, _password.text);
      await api.login(email, _password.text);
      // Invalidate whatever an earlier customer left in the cache.
      ref.invalidate(customerProvider);
      ref.invalidate(accountsProvider);
      ref.read(sessionProvider).signedIn();
    } on ApiException catch (e) {
      setState(() {
        _fieldErrors = serverFieldErrors(l, e);
        _error = switch (e.code) {
          'unauthenticated' => l.invalidCredentials,
          'conflict' => l.emailTaken,
          'invalid_input' => null, // shown next to the fields
          _ => errorText(l, e),
        };
      });
      _form.currentState!.validate();
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final signUp = widget.signUp;
    return Scaffold(
      appBar: AppBar(title: Text(signUp ? l.createAccount : l.signIn), actions: const [LanguageMenu()]),
      body: SafeArea(
        child: FormWidth(
          child: Form(
            key: _form,
            autovalidateMode: _submitted ? AutovalidateMode.onUserInteraction : AutovalidateMode.disabled,
            child: ListView(
              padding: const EdgeInsets.all(24),
              children: [
                TextFormField(
                  key: const Key('email'),
                  controller: _email,
                  decoration: InputDecoration(labelText: l.email, border: const OutlineInputBorder()),
                  keyboardType: TextInputType.emailAddress,
                  autofillHints: const [AutofillHints.email],
                  textInputAction: TextInputAction.next,
                  validator: validator(l, (v) => validateEmail(v ?? ''), serverError: () => _fieldErrors['email']),
                  onChanged: (_) => _clearServerError('email'),
                ),
                const SizedBox(height: 16),
                TextFormField(
                  key: const Key('password'),
                  controller: _password,
                  obscureText: _obscure,
                  decoration: InputDecoration(
                    labelText: l.password,
                    helperText: signUp ? l.passwordHint : null,
                    helperMaxLines: 2,
                    border: const OutlineInputBorder(),
                    suffixIcon: IconButton(
                      icon: Icon(_obscure ? Icons.visibility : Icons.visibility_off),
                      onPressed: () => setState(() => _obscure = !_obscure),
                    ),
                  ),
                  autofillHints: [signUp ? AutofillHints.newPassword : AutofillHints.password],
                  textInputAction: signUp ? TextInputAction.next : TextInputAction.done,
                  onFieldSubmitted: signUp ? null : (_) => _submit(),
                  validator: validator(
                    l,
                    // Signing in, any password is worth a try.
                    (v) => signUp ? validatePassword(v ?? '') : validateText(v ?? '', required: true, max: 1 << 10),
                    serverError: () => _fieldErrors['password'],
                  ),
                  onChanged: (_) => _clearServerError('password'),
                ),
                if (signUp) ...[
                  const SizedBox(height: 16),
                  TextFormField(
                    key: const Key('confirm'),
                    controller: _confirm,
                    obscureText: _obscure,
                    decoration: InputDecoration(labelText: l.confirmPassword, border: const OutlineInputBorder()),
                    textInputAction: TextInputAction.done,
                    onFieldSubmitted: (_) => _submit(),
                    validator: (v) => v == _password.text ? null : l.passwordsDiffer,
                  ),
                ],
                if (_error != null) ...[
                  const SizedBox(height: 16),
                  Text(
                    _error!,
                    key: const Key('form-error'),
                    style: TextStyle(color: Theme.of(context).colorScheme.error),
                  ),
                ],
                const SizedBox(height: 24),
                BusyButton(
                  key: const Key('submit'),
                  label: signUp ? l.register : l.signIn,
                  busy: _busy,
                  onPressed: _submit,
                ),
                const SizedBox(height: 8),
                TextButton(
                  onPressed: () => context.pushReplacement(signUp ? '/sign-in' : '/register'),
                  child: Text(signUp ? l.haveAccount : l.noAccount),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  void _clearServerError(String field) {
    if (_fieldErrors.containsKey(field)) {
      setState(() => _fieldErrors = {..._fieldErrors}..remove(field));
    }
  }
}
