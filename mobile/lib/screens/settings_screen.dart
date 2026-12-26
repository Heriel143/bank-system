import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../api/api_exception.dart';
import '../state/providers.dart';
import '../widgets/bot/bot.dart';
import '../widgets/common.dart';
import '../widgets/confirm_pin.dart';
import 'profile_screen.dart';

/// The Profile tab: who is signed in, their money and details, how BOT looks
/// and speaks, and signing out. Only rows that work today are here.
class SettingsScreen extends ConsumerWidget {
  const SettingsScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final locale = ref.watch(localeProvider).languageCode;
    final mode = ref.watch(themeModeProvider);
    final customer = ref.watch(customerProvider).value;
    final name = customer == null ? '' : '${customer.details.firstName} ${customer.details.lastName}'.trim();
    final trusted = ref.watch(sessionProvider).device != null;
    final bio = trusted ? ref.watch(biometricStateProvider).value : null;

    Widget group(String title, List<Widget> rows) => Padding(
      padding: const EdgeInsets.only(top: 20),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Padding(
            padding: const EdgeInsets.only(left: 4, bottom: 8),
            child: Semantics(
              header: true,
              child: Text(
                title,
                style: theme.textTheme.labelLarge?.copyWith(color: theme.colorScheme.onSurfaceVariant),
              ),
            ),
          ),
          SolidCard(
            padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
            child: Column(children: rows),
          ),
        ],
      ),
    );
    Widget chevron() => Icon(Icons.chevron_right, color: theme.colorScheme.onSurfaceVariant);

    return Scaffold(
      appBar: AppBar(title: Text(l.tabProfile), automaticallyImplyLeading: false),
      body: FormWidth(
        child: ListView(
          padding: const EdgeInsets.fromLTRB(20, 4, 20, 24),
          children: [
            if (customer != null)
              Row(
                children: [
                  Initials(name, size: 56),
                  const SizedBox(width: 14),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(name, style: theme.textTheme.titleLarge),
                        Text(l.customerNumber(customer.customerNumber), style: theme.textTheme.bodySmall),
                      ],
                    ),
                  ),
                ],
              ),
            group(l.profileMoney, [
              BotTile(
                key: const Key('profile-accounts'),
                icon: Icons.account_balance_wallet_outlined,
                title: l.myAccounts,
                trailing: chevron(),
                onTap: () => context.push('/accounts'),
              ),
              BotTile(
                key: const Key('profile-recipients'),
                icon: Icons.people_outline,
                title: l.recipientsTitle,
                trailing: chevron(),
                onTap: () => context.push('/recipients'),
              ),
              BotTile(
                key: const Key('profile-transfers'),
                icon: Icons.swap_horiz,
                title: l.transfersTitle,
                trailing: chevron(),
                onTap: () => context.push('/transfers'),
              ),
              BotTile(
                key: const Key('profile-cards'),
                icon: Icons.credit_card,
                title: l.cardsTitle,
                trailing: chevron(),
                onTap: () => context.push('/cards'),
              ),
              BotTile(
                key: const Key('profile-payments'),
                icon: Icons.receipt_long_outlined,
                title: l.paymentsTitle,
                trailing: chevron(),
                onTap: () => context.push('/payments'),
              ),
              BotTile(
                key: const Key('profile-limits'),
                icon: Icons.tune,
                title: l.limitsTitle,
                trailing: chevron(),
                onTap: () => context.push('/limits'),
              ),
              BotTile(
                key: const Key('profile-orders'),
                icon: Icons.autorenew,
                title: l.ordersTitle,
                trailing: chevron(),
                onTap: () => context.push('/standing-orders'),
              ),
              BotTile(
                key: const Key('profile-requests'),
                icon: Icons.south_west,
                title: l.requestsTitle,
                trailing: chevron(),
                onTap: () => context.push('/requests'),
              ),
            ]),
            group(l.profileYou, [
              BotTile(
                key: const Key('profile-details'),
                icon: Icons.person_outline,
                title: l.myDetails,
                subtitle: l.myDetailsBody,
                trailing: chevron(),
                onTap: () => context.push('/profile/details'),
              ),
              BotTile(
                key: const Key('profile-documents'),
                icon: Icons.badge_outlined,
                title: l.documentsTitle,
                trailing: chevron(),
                onTap: () => context.push('/documents'),
              ),
            ]),
            if (trusted)
              group(l.profileSecurity, [
                if (bio?.available == true)
                  BotTile(
                    key: const Key('fingerprint-row'),
                    icon: Icons.fingerprint,
                    title: l.fingerprintSignIn,
                    subtitle: l.fingerprintSignInBody,
                    trailing: Switch(
                      key: const Key('fingerprint-switch'),
                      value: bio!.on,
                      onChanged: (on) => setFingerprint(context, ref, on),
                    ),
                  ),
                BotTile(
                  key: const Key('profile-security'),
                  icon: Icons.lock_outline,
                  title: l.pinAndPhones,
                  subtitle: l.pinAndPhonesBody,
                  trailing: chevron(),
                  onTap: () => context.push('/security'),
                ),
              ]),
            group(l.profileSupport, [
              BotTile(
                key: const Key('profile-support'),
                icon: Icons.support_agent,
                title: l.supportTitle,
                subtitle: l.supportTileBody,
                trailing: chevron(),
                onTap: () => context.push('/support'),
              ),
            ]),
            group(l.appearance, [
              Padding(
                padding: const EdgeInsets.all(8),
                child: SizedBox(
                  width: double.infinity,
                  child: SegmentedButton<ThemeMode>(
                    showSelectedIcon: false,
                    segments: [
                      ButtonSegment(
                        value: ThemeMode.light,
                        label: Text(l.themeLight, key: const Key('theme-light')),
                      ),
                      ButtonSegment(
                        value: ThemeMode.dark,
                        label: Text(l.themeDark, key: const Key('theme-dark')),
                      ),
                      ButtonSegment(
                        value: ThemeMode.system,
                        label: Text(l.themeSystem, key: const Key('theme-system')),
                      ),
                    ],
                    selected: {mode},
                    onSelectionChanged: (s) => ref.read(themeModeProvider.notifier).set(s.single),
                  ),
                ),
              ),
            ]),
            group(l.language, [
              Padding(
                padding: const EdgeInsets.all(8),
                child: SizedBox(
                  width: double.infinity,
                  child: SegmentedButton<String>(
                    showSelectedIcon: false,
                    segments: [
                      ButtonSegment(
                        value: 'en',
                        label: Text(l.english, key: const Key('lang-en')),
                      ),
                      ButtonSegment(
                        value: 'sw',
                        label: Text(l.swahili, key: const Key('lang-sw')),
                      ),
                    ],
                    selected: {locale},
                    onSelectionChanged: (s) => ref.read(localeProvider.notifier).set(Locale(s.single)),
                  ),
                ),
              ),
            ]),
            const SizedBox(height: 20),
            SolidCard(
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
              child: Column(
                children: [
                  BotTile(
                    key: const Key('sign-out'),
                    icon: Icons.logout,
                    title: l.signOut,
                    onTap: () => signOut(context, ref),
                  ),
                  if (trusted)
                    BotTile(
                      key: const Key('forget-phone'),
                      icon: Icons.phonelink_erase_outlined,
                      title: l.forgetPhone,
                      subtitle: l.forgetPhoneBody,
                      onTap: () => forgetThisPhone(context, ref),
                    ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// Forgets this phone, after asking, and signs out: the phone check comes next.
Future<void> forgetThisPhone(BuildContext context, WidgetRef ref) async {
  final l = context.l10n;
  final ok = await showDialog<bool>(
    context: context,
    builder: (context) => AlertDialog(
      title: Text(l.forgetPhoneConfirm),
      content: Text(l.forgetPhoneBody),
      actions: [
        TextButton(onPressed: () => Navigator.pop(context, false), child: Text(l.cancel)),
        FilledButton(
          key: const Key('confirm-forget-phone'),
          onPressed: () => Navigator.pop(context, true),
          child: Text(l.forgetPhone),
        ),
      ],
    ),
  );
  if (ok != true) return;
  await ref.read(apiProvider).forgetDevice();
  ref.read(sessionProvider)
    ..forgotDevice()
    ..signedOut();
}

/// Turns fingerprint sign-in on (the fingerprint, then the PIN) or off.
Future<void> setFingerprint(BuildContext context, WidgetRef ref, bool on) async {
  final l = context.l10n;
  final messenger = ScaffoldMessenger.of(context);
  if (!on) {
    try {
      await ref.read(apiProvider).disableBiometric();
    } on ApiException catch (e) {
      if (context.mounted) showError(context, e);
    }
    ref.invalidate(biometricStateProvider);
    messenger.showSnackBar(SnackBar(content: Text(l.fingerprintOff)));
    return;
  }
  if (!await ref.read(biometricsProvider).check(l.fingerprintTurnOnTitle)) return;
  if (!context.mounted) return;
  final done = await askPinFor(
    context,
    title: l.fingerprintTurnOnTitle,
    body: l.fingerprintTurnOnBody,
    run: (ref, pin) => ref.read(apiProvider).enableBiometric(pin),
  );
  ref.invalidate(biometricStateProvider);
  if (done) messenger.showSnackBar(SnackBar(content: Text(l.fingerprintOn)));
}
