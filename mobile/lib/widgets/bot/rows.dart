import 'package:flutter/material.dart';

import '../../theme.dart';

/// A quick action on Home: a 52px circle and a label under it. The first,
/// [primary], is filled.
class ActionCircle extends StatelessWidget {
  const ActionCircle({super.key, required this.icon, required this.label, required this.onTap, this.primary = false});

  final IconData icon;
  final String label;
  final VoidCallback onTap;
  final bool primary;

  @override
  Widget build(BuildContext context) {
    final c = Theme.of(context).colorScheme;
    return Semantics(
      button: true,
      label: label,
      excludeSemantics: true,
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(BotTokens.radiusMd),
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: 4),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Container(
                width: 52,
                height: 52,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  color: primary ? c.primary : c.onSurface.withValues(alpha: 0.07),
                ),
                child: Icon(icon, size: 20, color: primary ? c.onPrimary : c.onSurface),
              ),
              const SizedBox(height: 8),
              Text(
                label,
                style: Theme.of(context).textTheme.labelSmall?.copyWith(fontWeight: FontWeight.w500),
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// An icon in a square, a title, a line under it, and something on the
/// right, often an amount: activity, recipients, settings.
class BotTile extends StatelessWidget {
  const BotTile({super.key, required this.title, this.subtitle, this.icon, this.leading, this.trailing, this.onTap});

  final String title;
  final String? subtitle;
  final IconData? icon;

  /// In place of [icon]: initials, say.
  final Widget? leading;
  final Widget? trailing;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final c = theme.colorScheme;
    final lead =
        leading ??
        (icon == null
            ? null
            : Container(
                width: 44,
                height: 44,
                decoration: BoxDecoration(
                  color: c.surfaceContainerHighest,
                  borderRadius: BorderRadius.circular(BotTokens.radiusSm),
                ),
                child: Icon(icon, size: 20, color: c.onSurface),
              ));
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(BotTokens.radiusMd),
      child: ConstrainedBox(
        constraints: const BoxConstraints(minHeight: 56),
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: 8, horizontal: 4),
          child: Row(
            children: [
              if (lead != null) ...[lead, const SizedBox(width: 12)],
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(title, style: theme.textTheme.titleSmall, maxLines: 1, overflow: TextOverflow.ellipsis),
                    if (subtitle != null)
                      Text(subtitle!, style: theme.textTheme.bodySmall, maxLines: 2, overflow: TextOverflow.ellipsis),
                  ],
                ),
              ),
              if (trailing != null) ...[const SizedBox(width: 12), trailing!],
            ],
          ),
        ),
      ),
    );
  }
}

/// Initials in a circle: the customer, or a recipient.
class Initials extends StatelessWidget {
  const Initials(this.name, {super.key, this.size = 44});

  final String name;
  final double size;

  static String of(String name) {
    final words = name.trim().split(RegExp(r'\s+')).where((w) => w.isNotEmpty).toList();
    if (words.isEmpty) return '?';
    final first = words.first.characters.first;
    final last = words.length > 1 ? words.last.characters.first : '';
    return (first + last).toUpperCase();
  }

  @override
  Widget build(BuildContext context) {
    final c = Theme.of(context).colorScheme;
    return ExcludeSemantics(
      child: Container(
        width: size,
        height: size,
        alignment: Alignment.center,
        decoration: BoxDecoration(color: c.primary, shape: BoxShape.circle),
        child: Text(
          of(name),
          style: Theme.of(context).textTheme.labelLarge?.copyWith(color: c.onPrimary, fontSize: size * 0.34),
        ),
      ),
    );
  }
}

/// A back button, a title, and perhaps "Step n of 3" with its bar.
class StepHeader extends StatelessWidget {
  const StepHeader({
    super.key,
    required this.title,
    this.step,
    this.of = 3,
    this.stepLabel,
    this.onBack,
    this.subtitle,
  });

  final String title;
  final String? subtitle;

  /// 1-based; no bar when null.
  final int? step;
  final int of;

  /// "Step 2 of 3", in the customer's language.
  final String? stepLabel;
  final VoidCallback? onBack;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final c = theme.colorScheme;
    final canPop = onBack != null || Navigator.of(context).canPop();
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        if (canPop)
          Padding(
            padding: const EdgeInsets.only(bottom: 12),
            child: IconButton(
              onPressed: onBack ?? () => Navigator.of(context).maybePop(),
              tooltip: MaterialLocalizations.of(context).backButtonTooltip,
              style: IconButton.styleFrom(backgroundColor: theme.cardTheme.color, fixedSize: const Size(44, 44)),
              icon: const Icon(Icons.arrow_back, size: 20),
            ),
          ),
        if (step != null) ...[
          if (stepLabel != null)
            Text(stepLabel!, style: theme.textTheme.labelMedium?.copyWith(color: c.onSurfaceVariant)),
          const SizedBox(height: 8),
          Row(
            children: [
              for (var i = 1; i <= of; i++) ...[
                if (i > 1) const SizedBox(width: 6),
                Expanded(
                  child: Container(
                    height: 4,
                    decoration: BoxDecoration(
                      color: i <= step! ? c.onSurface : c.outlineVariant,
                      borderRadius: BorderRadius.circular(2),
                    ),
                  ),
                ),
              ],
            ],
          ),
          const SizedBox(height: 20),
        ],
        Semantics(header: true, child: Text(title, style: theme.textTheme.headlineMedium)),
        if (subtitle != null) ...[
          const SizedBox(height: 6),
          Text(subtitle!, style: theme.textTheme.bodyMedium?.copyWith(color: c.onSurfaceVariant)),
        ],
      ],
    );
  }
}

/// Nothing here yet: an icon, a title, one line, and perhaps one action.
class EmptyState extends StatelessWidget {
  const EmptyState({
    super.key,
    required this.icon,
    required this.title,
    required this.body,
    this.action,
    this.onAction,
    this.actionKey,
  });

  final IconData icon;
  final String title, body;
  final String? action;
  final VoidCallback? onAction;
  final Key? actionKey;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final c = theme.colorScheme;
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(24),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Container(
              width: 64,
              height: 64,
              decoration: BoxDecoration(color: theme.cardTheme.color, shape: BoxShape.circle),
              child: Icon(icon, size: 28, color: c.onSurfaceVariant),
            ),
            const SizedBox(height: 16),
            Text(title, style: theme.textTheme.titleMedium, textAlign: TextAlign.center),
            const SizedBox(height: 6),
            Text(
              body,
              style: theme.textTheme.bodyMedium?.copyWith(color: c.onSurfaceVariant),
              textAlign: TextAlign.center,
            ),
            if (action != null && onAction != null) ...[
              const SizedBox(height: 20),
              OutlinedButton(key: actionKey, onPressed: onAction, child: Text(action!)),
            ],
          ],
        ),
      ),
    );
  }
}
