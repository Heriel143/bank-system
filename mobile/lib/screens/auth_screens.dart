import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../state/providers.dart';
import '../widgets/bot/bot.dart';
import '../widgets/common.dart';
import 'login_screens.dart';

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

/// The first screen on a phone BOT doesn't know: open an account, or prove
/// you already have one.
class WelcomeScreen extends ConsumerWidget {
  const WelcomeScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final expired = ref.watch(sessionProvider).expiredByServer;
    return Scaffold(
      body: GlowBackground(
        height: 460,
        child: SafeArea(
          child: FormWidth(
            child: LayoutBuilder(
              builder: (context, box) => SingleChildScrollView(
                padding: const EdgeInsets.fromLTRB(24, 12, 24, 24),
                child: ConstrainedBox(
                  constraints: BoxConstraints(minHeight: box.maxHeight - 36),
                  child: IntrinsicHeight(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        const Row(children: [BotWordmark(), Spacer(), LanguageSwitch()]),
                        const Spacer(),
                        const SizedBox(height: 24),
                        const _TiltedCard(),
                        const SizedBox(height: 36),
                        Semantics(header: true, child: Text(l.welcomeHeadline, style: theme.textTheme.displaySmall)),
                        const SizedBox(height: 12),
                        Text(
                          l.welcomeBody,
                          style: theme.textTheme.bodyLarge?.copyWith(color: theme.colorScheme.onSurfaceVariant),
                        ),
                        if (expired) ...[const SizedBox(height: 16), NoticeCard(text: l.sessionExpired)],
                        const Spacer(),
                        const SizedBox(height: 24),
                        FilledButton(
                          key: const Key('create-account'),
                          onPressed: () => context.push('/register'),
                          child: Text(l.createAccount),
                        ),
                        const SizedBox(height: 12),
                        OutlinedButton(
                          key: const Key('have-account'),
                          onPressed: () => context.push('/phone'),
                          child: Text(l.haveAccount2),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// A card at a slant, for the look: no one's real money.
class _TiltedCard extends StatelessWidget {
  const _TiltedCard();

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return ExcludeSemantics(
      child: Center(
        child: Transform.rotate(
          angle: -0.08,
          child: SizedBox(
            width: 280,
            child: FrostedCard(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      const BotWordmark(size: 18),
                      const Spacer(),
                      Icon(Icons.contactless_outlined, color: theme.colorScheme.onSurfaceVariant),
                    ],
                  ),
                  const SizedBox(height: 28),
                  const FittedBox(child: BigAmount(125000000, 'TZS', size: 34)),
                  const SizedBox(height: 6),
                  Text('•••• 0017', style: theme.textTheme.bodySmall),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}
