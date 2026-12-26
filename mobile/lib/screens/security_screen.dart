import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:intl/intl.dart';

import '../api/api_exception.dart';
import '../api/models.dart';
import '../state/providers.dart';
import '../widgets/bot/bot.dart';
import '../widgets/common.dart';
import '../widgets/confirm_pin.dart';
import 'login_screens.dart';
import 'settings_screen.dart';

/// PIN and phones: change the PIN, and see (and forget) the phones BOT trusts.
class SecurityScreen extends ConsumerWidget {
  const SecurityScreen({super.key});

  Future<void> _changePin(BuildContext context, WidgetRef ref) async {
    final l = context.l10n;
    String? current;
    final ok = await askPinFor(
      context,
      title: l.changePin,
      body: l.changePinBody,
      // Checked now, so a wrong one shows here, with the tries left.
      run: (ref, pin) async {
        await ref.read(apiProvider).confirmWithPin(pin);
        current = pin;
      },
    );
    if (!ok || !context.mounted) return;
    final changed = await Navigator.of(
      context,
    ).push<bool>(MaterialPageRoute(builder: (_) => _NewPinScreen(current: current!)));
    if (changed == true && context.mounted) {
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(l.pinChanged)));
    }
  }

  Future<void> _forget(BuildContext context, WidgetRef ref, TrustedPhone phone) async {
    final l = context.l10n;
    final ok = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text(l.forgetOtherPhone(phone.name)),
        content: Text(l.forgetOtherPhoneBody),
        actions: [
          TextButton(onPressed: () => Navigator.pop(context, false), child: Text(l.cancel)),
          FilledButton(
            key: const Key('confirm-forget-other'),
            onPressed: () => Navigator.pop(context, true),
            child: Text(l.forget),
          ),
        ],
      ),
    );
    if (ok != true) return;
    try {
      await ref.read(apiProvider).forgetPhone(phone.id);
    } on ApiException catch (e) {
      if (context.mounted) showError(context, e);
    }
    ref.invalidate(phonesProvider);
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    final thisId = ref.watch(sessionProvider).device?.id;
    final phones = ref.watch(phonesProvider);
    return Scaffold(
      appBar: AppBar(title: Text(l.pinAndPhones)),
      body: FormWidth(
        child: ListView(
          padding: const EdgeInsets.fromLTRB(20, 4, 20, 24),
          children: [
            SolidCard(
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
              child: BotTile(
                key: const Key('change-pin'),
                icon: Icons.pin_outlined,
                title: l.changePin,
                trailing: Icon(Icons.chevron_right, color: theme.colorScheme.onSurfaceVariant),
                onTap: () => _changePin(context, ref),
              ),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(4, 24, 4, 8),
              child: Semantics(
                header: true,
                child: Text(
                  l.trustedPhones,
                  style: theme.textTheme.labelLarge?.copyWith(color: theme.colorScheme.onSurfaceVariant),
                ),
              ),
            ),
            AsyncView(
              value: phones,
              onRetry: () => ref.invalidate(phonesProvider),
              data: (list) => SolidCard(
                padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                child: Column(
                  children: [
                    for (final p in list)
                      BotTile(
                        key: Key('phone-${p.id}'),
                        icon: p.biometric ? Icons.fingerprint : Icons.smartphone,
                        title: p.name,
                        subtitle: l.lastUsedOn(DateFormat.yMMMd(locale).add_Hm().format(p.lastUsedAt.toLocal())),
                        trailing: p.id == thisId
                            ? StatusPill(l.thisPhone)
                            : TextButton(
                                key: Key('forget-${p.id}'),
                                onPressed: () => _forget(context, ref, p),
                                child: Text(l.forget),
                              ),
                      ),
                    if (thisId != null)
                      BotTile(
                        key: const Key('forget-this-phone'),
                        icon: Icons.phonelink_erase_outlined,
                        title: l.forgetPhone,
                        subtitle: l.forgetPhoneBody,
                        onTap: () => forgetThisPhone(context, ref),
                      ),
                  ],
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// The new PIN, twice. A wrong current PIN sends the customer back.
class _NewPinScreen extends ConsumerStatefulWidget {
  const _NewPinScreen({required this.current});

  final String current;

  @override
  ConsumerState<_NewPinScreen> createState() => _NewPinScreenState();
}

class _NewPinScreenState extends ConsumerState<_NewPinScreen> {
  bool _busy = false;
  String? _error;

  Future<void> _save(String pin) async {
    final l = context.l10n;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await ref.read(apiProvider).setPin(widget.current, pin);
      if (mounted) Navigator.of(context).pop(true);
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = errorText(l, e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    return Scaffold(
      appBar: AppBar(title: Text(l.newPinTitle)),
      body: FormWidth(
        child: ListView(
          padding: const EdgeInsets.fromLTRB(24, 16, 24, 24),
          children: [PinChooser(key: const Key('new-pin'), busy: _busy, error: _error, onChosen: _save)],
        ),
      ),
    );
  }
}
