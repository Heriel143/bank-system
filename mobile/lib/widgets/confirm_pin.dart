import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../api/api_exception.dart';
import '../state/providers.dart';
import '../theme/tokens.dart';
import 'bot/bot.dart';
import 'common.dart';

/// Asks for the PIN, or the fingerprint where it's on, before money moves.
/// Returns a confirm token for one payment, or null when the customer backs
/// out. When BOT stops trusting the phone (five wrong PINs), it signs out:
/// the phone check comes next.
Future<String?> askToConfirm(BuildContext context, {required String title}) => showModalBottomSheet<String>(
  context: context,
  isScrollControlled: true,
  useSafeArea: true,
  useRootNavigator: true, // above the tab bar
  builder: (context) => _ConfirmPin(
    title: title,
    body: context.l10n.payConfirmBody,
    fingerprint: true,
    withPin: (ref, pin) => ref.read(apiProvider).confirmWithPin(pin),
  ),
);

/// Asks for the PIN and runs [run] with it: wrong PINs are shown in the sheet,
/// with the tries left. True once [run] succeeds.
Future<bool> askPinFor(
  BuildContext context, {
  required String title,
  required String body,
  required Future<void> Function(WidgetRef ref, String pin) run,
}) async {
  final done = await showModalBottomSheet<String>(
    context: context,
    isScrollControlled: true,
    useSafeArea: true,
    useRootNavigator: true, // above the tab bar
    builder: (_) => _ConfirmPin(
      title: title,
      body: body,
      withPin: (ref, pin) async {
        await run(ref, pin);
        return 'ok';
      },
    ),
  );
  return done != null;
}

class _ConfirmPin extends ConsumerStatefulWidget {
  const _ConfirmPin({required this.title, required this.body, required this.withPin, this.fingerprint = false});

  final String title, body;
  final Future<String> Function(WidgetRef ref, String pin) withPin;

  /// Offer the fingerprint first, where it's on.
  final bool fingerprint;

  @override
  ConsumerState<_ConfirmPin> createState() => _ConfirmPinState();
}

class _ConfirmPinState extends ConsumerState<_ConfirmPin> {
  final _pad = PinController();
  bool _busy = false, _fingerprint = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _start());
  }

  @override
  void dispose() {
    _pad.dispose();
    super.dispose();
  }

  /// With fingerprint sign-in on, the fingerprint first.
  Future<void> _start() async {
    if (!widget.fingerprint) return;
    final state = await fingerprintState(ref.read(biometricsProvider), ref.read(apiProvider));
    if (!mounted || !state.on) return;
    setState(() => _fingerprint = true);
    await _useFingerprint();
  }

  Future<void> _useFingerprint() async {
    final l = context.l10n;
    final ok = await ref.read(biometricsProvider).check(l.fingerprintReasonPay);
    if (!ok || !mounted) return; // the PIN pad is there
    await _confirm(() => ref.read(apiProvider).confirmWithBiometric());
  }

  Future<void> _confirm(Future<String> Function() get) async {
    final l = context.l10n;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final token = await get();
      if (mounted) Navigator.of(context).pop(token);
    } on ApiException catch (e) {
      _pad.clear();
      if (!mounted) return;
      if (e.code == 'device_not_trusted') {
        Navigator.of(context).pop();
        ref.read(sessionProvider)
          ..forgotDevice()
          ..signedOut();
        return;
      }
      if (e.code == 'biometric_off') {
        ref.invalidate(biometricStateProvider);
        setState(() => _fingerprint = false);
        return;
      }
      setState(() => _error = errorText(l, e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    return SingleChildScrollView(
      key: const Key('confirm-pin'),
      padding: const EdgeInsets.fromLTRB(24, 0, 24, 24),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Semantics(
            header: true,
            child: Text(widget.title, textAlign: TextAlign.center, style: theme.textTheme.titleLarge),
          ),
          const SizedBox(height: 4),
          Text(widget.body, textAlign: TextAlign.center, style: theme.textTheme.bodyMedium),
          const SizedBox(height: BotTokens.s4),
          if (_busy) const LinearProgressIndicator(),
          PinPad(
            controller: _pad,
            enabled: !_busy,
            error: _error,
            onCompleted: (pin) => _confirm(() => widget.withPin(ref, pin)),
          ),
          if (_fingerprint)
            TextButton.icon(
              key: const Key('use-fingerprint'),
              onPressed: _busy ? null : _useFingerprint,
              icon: const Icon(Icons.fingerprint),
              label: Text(l.useFingerprint),
            ),
        ],
      ),
    );
  }
}
