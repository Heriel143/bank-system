import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../api/api_exception.dart';
import '../api/models.dart';
import '../state/providers.dart';
import '../theme.dart';
import '../util/validation.dart';
import '../widgets/bot/bot.dart';
import '../widgets/common.dart';

// Signing in with a PIN on a phone BOT trusts. A phone earns that trust once:
// the name on an account, its number and the phone on record, then a code by
// SMS, then the PIN. After that, the PIN alone.

/// After any sign-in: keeps the customer's name for the PIN screen's
/// greeting, drops what an earlier customer left in the cache, and lets the
/// router take them in.
Future<void> afterSignIn(WidgetRef ref) async {
  final api = ref.read(apiProvider);
  try {
    final me = await api.me();
    if (me != null) await api.rememberName(me.details.firstName, me.details.lastName);
  } on ApiException {
    // Only the greeting misses out.
  }
  ref.invalidate(customerProvider);
  ref.invalidate(accountsProvider);
  await ref.read(sessionProvider).signedInWith(api);
}

/// Mirrors the server's PIN rules, so a weak PIN is caught before it's sent:
/// four digits, not all the same, not a run up or down.
Issue? validatePin(String pin) {
  if (!RegExp(r'^[0-9]{4}$').hasMatch(pin)) return const Issue(IssueKind.pinFormat);
  final d = pin.codeUnits.map((c) => c - 48).toList();
  bool all(bool Function(int a, int b) f) => [for (var i = 1; i < d.length; i++) f(d[i - 1], d[i])].every((x) => x);
  if (all((a, b) => a == b) || all((a, b) => b == a + 1) || all((a, b) => b == a - 1)) {
    return const Issue(IssueKind.weakPin);
  }
  return null;
}

/// The details of a phone check, carried from screen to screen.
class PhoneFlow {
  const PhoneFlow({
    required this.purpose,
    required this.name,
    required this.accountNumber,
    required this.phone,
    required this.challenge,
    this.token,
  });

  final PhonePurpose purpose;
  final String name, accountNumber, phone;
  final PhoneChallenge challenge;

  /// From the code: what the last step spends.
  final String? token;

  PhoneFlow copyWith({PhoneChallenge? challenge, String? token}) => PhoneFlow(
    purpose: purpose,
    name: name,
    accountNumber: accountNumber,
    phone: phone,
    challenge: challenge ?? this.challenge,
    token: token ?? this.token,
  );
}

/// "BOT", and its ember dot.
class BotWordmark extends StatelessWidget {
  const BotWordmark({super.key, this.size = 28});

  final double size;

  @override
  Widget build(BuildContext context) {
    final style = TextStyle(
      fontFamily: BotTokens.font,
      fontSize: size,
      fontWeight: FontWeight.w700,
      letterSpacing: size * -0.04,
      color: Theme.of(context).colorScheme.onSurface,
    );
    return Semantics(
      label: context.l10n.appName,
      excludeSemantics: true,
      child: Text.rich(
        TextSpan(
          text: 'BOT',
          style: style,
          children: const [
            TextSpan(
              text: '.',
              style: TextStyle(color: BotTokens.ember),
            ),
          ],
        ),
      ),
    );
  }
}

/// EN | SW, as a pill.
class LanguageSwitch extends ConsumerWidget {
  const LanguageSwitch({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final current = ref.watch(localeProvider).languageCode;
    final c = Theme.of(context).colorScheme;
    Widget option(String code, String label, String name) {
      final on = code == current;
      return Semantics(
        button: true,
        selected: on,
        label: name,
        excludeSemantics: true,
        child: InkWell(
          key: Key('lang-$code'),
          customBorder: const StadiumBorder(),
          onTap: () => ref.read(localeProvider.notifier).set(Locale(code)),
          child: Container(
            height: 32,
            padding: const EdgeInsets.symmetric(horizontal: 12),
            alignment: Alignment.center,
            decoration: ShapeDecoration(shape: const StadiumBorder(), color: on ? c.primary : Colors.transparent),
            child: Text(
              label,
              style: Theme.of(context).textTheme.labelSmall?.copyWith(color: on ? c.onPrimary : c.onSurface),
            ),
          ),
        ),
      );
    }

    final l = context.l10n;
    return Semantics(
      label: l.language,
      container: true,
      child: Container(
        padding: const EdgeInsets.all(3),
        decoration: ShapeDecoration(shape: const StadiumBorder(), color: context.bot.frostedFill),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [option('en', 'EN', l.english), option('sw', 'SW', l.swahili)],
        ),
      ),
    );
  }
}

/// The plain frame of a login step: back, a header, then the content.
class _StepScaffold extends StatelessWidget {
  const _StepScaffold({required this.header, required this.children});

  final Widget header;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: SafeArea(
        child: FormWidth(
          child: ListView(
            padding: const EdgeInsets.fromLTRB(24, 16, 24, 24),
            children: [header, const SizedBox(height: 24), ...children],
          ),
        ),
      ),
    );
  }
}

/// Choosing a PIN: once, then again to be sure. [onChosen] sends it; its
/// error, if any, comes back through [error].
class PinChooser extends StatefulWidget {
  const PinChooser({super.key, required this.onChosen, this.busy = false, this.error});

  final Future<void> Function(String pin) onChosen;
  final bool busy;
  final String? error;

  @override
  State<PinChooser> createState() => _PinChooserState();
}

class _PinChooserState extends State<PinChooser> {
  final _pad = PinController();
  String? _first;
  String? _error;

  @override
  void dispose() {
    _pad.dispose();
    super.dispose();
  }

  void _entered(String pin) {
    final l = context.l10n;
    _pad.clear();
    if (_first == null) {
      final issue = validatePin(pin);
      setState(() => _error = issue == null ? null : issueText(l, issue));
      if (issue == null) setState(() => _first = pin);
      return;
    }
    if (pin != _first) {
      setState(() {
        _first = null;
        _error = l.pinsDiffer;
      });
      return;
    }
    setState(() => _error = null);
    widget.onChosen(pin).whenComplete(() {
      if (mounted) setState(() => _first = null);
    });
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    return Column(
      children: [
        Text(
          _first == null ? l.createPinBody : l.confirmPinBody,
          key: Key(_first == null ? 'pin-first' : 'pin-again'),
          textAlign: TextAlign.center,
          style: theme.textTheme.bodyMedium?.copyWith(color: theme.colorScheme.onSurfaceVariant),
        ),
        if (_first != null) ...[const SizedBox(height: 4), Text(l.confirmPinTitle, style: theme.textTheme.titleMedium)],
        const SizedBox(height: 24),
        if (widget.busy) const LinearProgressIndicator(),
        PinPad(controller: _pad, onCompleted: _entered, enabled: !widget.busy, error: _error ?? widget.error),
      ],
    );
  }
}

/// Step 1 of 3 of opening an account: the email.
class RegisterScreen extends StatefulWidget {
  const RegisterScreen({super.key, this.email});

  final String? email;

  @override
  State<RegisterScreen> createState() => _RegisterScreenState();
}

class _RegisterScreenState extends State<RegisterScreen> {
  final _form = GlobalKey<FormState>();
  late final _email = TextEditingController(text: widget.email);

  @override
  void dispose() {
    _email.dispose();
    super.dispose();
  }

  void _next() {
    if (!_form.currentState!.validate()) return;
    context.push('/register/pin', extra: _email.text.trim());
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    return _StepScaffold(
      header: StepHeader(title: l.registerTitle, subtitle: l.registerBody, step: 1, stepLabel: l.stepOf(1, 3)),
      children: [
        Form(
          key: _form,
          child: TextFormField(
            key: const Key('email'),
            controller: _email,
            decoration: InputDecoration(labelText: l.email),
            keyboardType: TextInputType.emailAddress,
            autofillHints: const [AutofillHints.email],
            textInputAction: TextInputAction.done,
            onFieldSubmitted: (_) => _next(),
            validator: validator(l, (v) => validateEmail(v ?? '')),
          ),
        ),
        const SizedBox(height: 24),
        BusyButton(key: const Key('submit'), label: l.continueLabel, onPressed: _next),
      ],
    );
  }
}

/// Step 2 of 3: the PIN. Choosing it opens the account and trusts this phone.
class CreatePinScreen extends ConsumerStatefulWidget {
  const CreatePinScreen({super.key, required this.email});

  final String email;

  @override
  ConsumerState<CreatePinScreen> createState() => _CreatePinScreenState();
}

class _CreatePinScreenState extends ConsumerState<CreatePinScreen> {
  bool _busy = false;
  String? _error;

  Future<void> _chosen(String pin) async {
    final l = context.l10n;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await ref.read(apiProvider).signUp(widget.email, pin);
      await afterSignIn(ref);
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(
        () => _error = switch (e.code) {
          'conflict' => l.emailTaken,
          _ when e.fields.containsKey('email') => serverFieldText(
            l,
            'email',
            e.fieldCodes['email'],
            e.fields['email']!,
          ),
          _ => errorText(l, e),
        },
      );
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    return _StepScaffold(
      header: StepHeader(title: l.createPinTitle, step: 2, stepLabel: l.stepOf(2, 3)),
      children: [PinChooser(onChosen: _chosen, busy: _busy, error: _error)],
    );
  }
}

/// The phone check, step 1: who you are.
class PhoneCheckScreen extends ConsumerStatefulWidget {
  const PhoneCheckScreen({super.key, this.purpose = PhonePurpose.trustPhone, this.again = false});

  final PhonePurpose purpose;

  /// BOT stopped trusting this phone: say why.
  final bool again;

  @override
  ConsumerState<PhoneCheckScreen> createState() => _PhoneCheckScreenState();
}

class _PhoneCheckScreenState extends ConsumerState<PhoneCheckScreen> {
  final _form = GlobalKey<FormState>();
  final _name = TextEditingController();
  final _account = TextEditingController();
  final _phone = TextEditingController();
  bool _busy = false;
  String? _error;

  @override
  void dispose() {
    _name.dispose();
    _account.dispose();
    _phone.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    if (!_form.currentState!.validate()) return;
    final l = context.l10n;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final name = _name.text.trim(), account = _account.text.replaceAll(' ', ''), phone = _phone.text.trim();
      final challenge = await ref
          .read(apiProvider)
          .startPhone(purpose: widget.purpose, name: name, accountNumber: account, phone: phone);
      if (!mounted) return;
      unawaited(
        context.push(
          '/phone/code',
          extra: PhoneFlow(
            purpose: widget.purpose,
            name: name,
            accountNumber: account,
            phone: phone,
            challenge: challenge,
          ),
        ),
      );
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = errorText(l, e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final reset = widget.purpose == PhonePurpose.resetPin;
    return _StepScaffold(
      header: StepHeader(
        title: reset ? l.resetPinTitle : l.phoneCheckTitle,
        subtitle: reset ? l.resetPinBody : l.phoneCheckBody,
        step: 1,
        stepLabel: l.stepOf(1, 3),
        onBack: () => context.canPop() ? context.pop() : context.go('/welcome'),
      ),
      children: [
        if (widget.again) ...[
          NoticeCard(
            key: const Key('not-trusted'),
            text: l.errDeviceNotTrusted,
            icon: Icons.shield_outlined,
            error: false,
          ),
          const SizedBox(height: 16),
        ],
        Form(
          key: _form,
          child: Column(
            children: [
              TextFormField(
                key: const Key('name'),
                controller: _name,
                decoration: InputDecoration(labelText: l.nameOnAccount, hintText: l.nameOnAccountHint),
                textCapitalization: TextCapitalization.words,
                autofillHints: const [AutofillHints.name],
                textInputAction: TextInputAction.next,
                validator: validator(l, (v) => validateText(v ?? '', required: true, max: 200)),
              ),
              const SizedBox(height: 16),
              TextFormField(
                key: const Key('account'),
                controller: _account,
                decoration: InputDecoration(labelText: l.accountNumber),
                keyboardType: TextInputType.number,
                textInputAction: TextInputAction.next,
                validator: validator(l, (v) => validateAccountNumber(v ?? '')),
              ),
              const SizedBox(height: 16),
              TextFormField(
                key: const Key('phone'),
                controller: _phone,
                decoration: InputDecoration(labelText: l.phone, hintText: l.phoneHint),
                keyboardType: TextInputType.phone,
                autofillHints: const [AutofillHints.telephoneNumber],
                textInputAction: TextInputAction.done,
                onFieldSubmitted: (_) => _submit(),
                validator: validator(l, (v) => validatePhone(v ?? '')),
              ),
            ],
          ),
        ),
        if (_error != null) ...[const SizedBox(height: 16), NoticeCard(key: const Key('form-error'), text: _error!)],
        const SizedBox(height: 24),
        BusyButton(key: const Key('submit'), label: l.sendCode, busy: _busy, onPressed: _submit),
      ],
    );
  }
}

/// The phone check, step 2: the code from the text.
class PhoneCodeScreen extends ConsumerStatefulWidget {
  const PhoneCodeScreen({super.key, required this.flow, this.now = DateTime.now});

  final PhoneFlow flow;
  final DateTime Function() now;

  @override
  ConsumerState<PhoneCodeScreen> createState() => _PhoneCodeScreenState();
}

class _PhoneCodeScreenState extends ConsumerState<PhoneCodeScreen> {
  final _pad = PinController();
  late PhoneFlow _flow = widget.flow;
  Timer? _tick;
  bool _busy = false;
  String? _error;

  /// Seconds until another code may be sent: counted down here, from when
  /// the server said, and stopped at zero.
  int _wait = 0;

  @override
  void initState() {
    super.initState();
    _countDown();
  }

  void _countDown() {
    _tick?.cancel();
    final ms = _flow.challenge.resendAt.difference(widget.now()).inMilliseconds;
    _wait = ms <= 0 ? 0 : (ms / 1000).ceil();
    if (_wait == 0) return;
    _tick = Timer.periodic(const Duration(seconds: 1), (t) {
      if (!mounted) return t.cancel();
      setState(() => _wait--);
      if (_wait <= 0) t.cancel();
    });
  }

  @override
  void dispose() {
    _tick?.cancel();
    _pad.dispose();
    super.dispose();
  }

  Future<void> _verify(String code) async {
    final l = context.l10n;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final token = await ref.read(apiProvider).verifyPhone(_flow.challenge.id, code);
      if (!mounted) return;
      _pad.clear();
      unawaited(context.push('/phone/pin', extra: _flow.copyWith(token: token)));
    } on ApiException catch (e) {
      _pad.clear();
      if (mounted) setState(() => _error = errorText(l, e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _resend() async {
    final l = context.l10n;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final challenge = await ref
          .read(apiProvider)
          .startPhone(purpose: _flow.purpose, name: _flow.name, accountNumber: _flow.accountNumber, phone: _flow.phone);
      _pad.clear();
      if (!mounted) return;
      setState(() {
        _flow = _flow.copyWith(challenge: challenge);
        _countDown();
      });
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(l.codeSent)));
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = errorText(l, e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final wait = _wait;
    return _StepScaffold(
      header: StepHeader(
        title: l.codeTitle,
        subtitle: l.codeBody(_flow.challenge.maskedPhone),
        step: 2,
        stepLabel: l.stepOf(2, 3),
      ),
      children: [
        if (_busy) const LinearProgressIndicator(),
        PinPad(controller: _pad, length: 6, boxes: true, enabled: !_busy, onCompleted: _verify, error: _error),
        const SizedBox(height: 8),
        Center(
          child: TextButton(
            key: const Key('resend'),
            onPressed: wait > 0 || _busy ? null : _resend,
            child: Text(wait > 0 ? l.resendIn(wait) : l.resendCode),
          ),
        ),
        Text(l.codeNeverAsk, textAlign: TextAlign.center, style: theme.textTheme.bodySmall),
      ],
    );
  }
}

/// The phone check, step 3: the PIN, or a new one after forgetting it.
class PhonePinScreen extends ConsumerStatefulWidget {
  const PhonePinScreen({super.key, required this.flow});

  final PhoneFlow flow;

  @override
  ConsumerState<PhonePinScreen> createState() => _PhonePinScreenState();
}

class _PhonePinScreenState extends ConsumerState<PhonePinScreen> {
  final _pad = PinController();
  bool _busy = false;
  String? _error;

  /// The token is spent, or out of tries: only starting again helps.
  bool _over = false;

  @override
  void dispose() {
    _pad.dispose();
    super.dispose();
  }

  Future<void> _complete({String? pin, String? newPin}) async {
    final l = context.l10n;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await ref.read(apiProvider).completePhone(widget.flow.token!, pin: pin, newPin: newPin);
      await afterSignIn(ref);
    } on ApiException catch (e) {
      _pad.clear();
      if (!mounted) return;
      setState(() {
        _error = errorText(l, e);
        _over = const {'too_many_tries', 'code_expired', 'code_used'}.contains(e.code);
      });
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final reset = widget.flow.purpose == PhonePurpose.resetPin;
    return _StepScaffold(
      header: StepHeader(
        title: reset ? l.newPinTitle : l.enterPinTitle,
        subtitle: reset ? null : l.enterPinBody,
        step: 3,
        stepLabel: l.stepOf(3, 3),
      ),
      children: [
        if (_over) ...[
          NoticeCard(key: const Key('form-error'), text: _error ?? ''),
          const SizedBox(height: 24),
          OutlinedButton(
            key: const Key('start-again'),
            onPressed: () => context.go(reset ? '/phone?purpose=reset_pin' : '/phone'),
            child: Text(l.resendCode),
          ),
        ] else if (reset)
          PinChooser(
            onChosen: (p) => _complete(newPin: p),
            busy: _busy,
            error: _error,
          )
        else ...[
          if (_busy) const LinearProgressIndicator(),
          PinPad(
            controller: _pad,
            enabled: !_busy,
            onCompleted: (p) => _complete(pin: p),
            error: _error,
          ),
        ],
      ],
    );
  }
}

/// Every sign-in on a trusted phone: the PIN alone.
class PinLoginScreen extends ConsumerStatefulWidget {
  const PinLoginScreen({super.key});

  @override
  ConsumerState<PinLoginScreen> createState() => _PinLoginScreenState();
}

class _PinLoginScreenState extends ConsumerState<PinLoginScreen> {
  final _pad = PinController();
  bool _busy = false, _fingerprint = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _offerFingerprint());
  }

  /// With fingerprint sign-in on, the fingerprint first; the PIN pad stays.
  Future<void> _offerFingerprint() async {
    final state = await fingerprintState(ref.read(biometricsProvider), ref.read(apiProvider));
    if (!mounted || !state.on) return;
    setState(() => _fingerprint = true);
    await _useFingerprint();
  }

  Future<void> _useFingerprint() async {
    final l = context.l10n;
    if (!await ref.read(biometricsProvider).check(l.fingerprintReasonSignIn) || !mounted) return;
    await _attempt(() => ref.read(apiProvider).biometricLogin());
  }

  @override
  void dispose() {
    _pad.dispose();
    super.dispose();
  }

  Future<void> _signIn(String pin) => _attempt(() => ref.read(apiProvider).pinLogin(pin));

  Future<void> _attempt(Future<void> Function() signIn) async {
    final l = context.l10n;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await signIn();
      await afterSignIn(ref);
    } on ApiException catch (e) {
      _pad.clear();
      if (!mounted) return;
      if (e.code == 'device_not_trusted') {
        // The API forgot this phone already; the phone check comes next.
        ref.read(sessionProvider).forgotDevice();
        context.go('/phone?again=1');
        return;
      }
      if (e.code == 'biometric_off') {
        ref.invalidate(biometricStateProvider);
        setState(() => _fingerprint = false);
      }
      setState(() => _error = errorText(l, e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _notMe() async {
    await ref.read(apiProvider).forgetDevice();
    ref.read(sessionProvider).forgotDevice();
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final session = ref.watch(sessionProvider);
    final device = session.device;
    final first = device?.firstName ?? '';
    return Scaffold(
      body: GlowBackground(
        height: 380,
        child: SafeArea(
          child: FormWidth(
            child: ListView(
              padding: const EdgeInsets.fromLTRB(24, 16, 24, 24),
              children: [
                const Row(
                  mainAxisAlignment: MainAxisAlignment.spaceBetween,
                  children: [BotWordmark(), LanguageSwitch()],
                ),
                const SizedBox(height: 40),
                Center(child: Initials(device?.fullName.isNotEmpty == true ? device!.fullName : 'BOT', size: 72)),
                const SizedBox(height: 12),
                Semantics(
                  header: true,
                  child: Text(
                    first.isEmpty ? l.welcomeBackNoName : l.welcomeBack(first),
                    textAlign: TextAlign.center,
                    style: theme.textTheme.headlineMedium,
                  ),
                ),
                const SizedBox(height: 4),
                Text(l.enterPinTitle, textAlign: TextAlign.center, style: theme.textTheme.bodyMedium),
                if (session.expiredByServer) ...[
                  const SizedBox(height: 8),
                  Text(l.sessionExpired, textAlign: TextAlign.center, style: theme.textTheme.bodySmall),
                ],
                const SizedBox(height: 20),
                if (_busy) const LinearProgressIndicator(),
                PinPad(controller: _pad, enabled: !_busy, onCompleted: _signIn, error: _error),
                if (_fingerprint)
                  Center(
                    child: TextButton.icon(
                      key: const Key('fingerprint-sign-in'),
                      onPressed: _busy ? null : _useFingerprint,
                      icon: const Icon(Icons.fingerprint),
                      label: Text(l.signInWithFingerprint),
                    ),
                  ),
                const SizedBox(height: 8),
                Wrap(
                  alignment: WrapAlignment.spaceBetween,
                  children: [
                    TextButton(
                      key: const Key('forgot-pin'),
                      onPressed: () => context.push('/phone?purpose=reset_pin'),
                      child: Text(l.forgotPin),
                    ),
                    TextButton(
                      key: const Key('not-me'),
                      onPressed: _notMe,
                      child: Text(first.isEmpty ? l.notYouNoName : l.notYou(first)),
                    ),
                  ],
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
