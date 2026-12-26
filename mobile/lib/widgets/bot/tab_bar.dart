import 'package:flutter/material.dart';

import '../../theme.dart';

class BotTab {
  const BotTab(this.icon, this.label, {this.key});

  final IconData icon;
  final String label;
  final Key? key;
}

/// The dark floating pill: the current tab shows its name; the others are
/// icons, named for screen readers and in tooltips.
class BotTabBar extends StatelessWidget {
  const BotTabBar({super.key, required this.tabs, required this.current, required this.onTap});

  final List<BotTab> tabs;
  final int current;
  final ValueChanged<int> onTap;

  @override
  Widget build(BuildContext context) {
    final bot = context.bot;
    final text = Theme.of(context).textTheme;
    return Semantics(
      container: true,
      explicitChildNodes: true,
      child: Container(
        height: 64,
        padding: const EdgeInsets.symmetric(horizontal: 8),
        decoration: ShapeDecoration(
          color: bot.tabBar,
          shape: const StadiumBorder(),
          shadows: const [BoxShadow(color: Color(0x33000000), blurRadius: 24, offset: Offset(0, 10))],
        ),
        child: Row(
          mainAxisAlignment: MainAxisAlignment.spaceBetween,
          children: [
            for (final (i, t) in tabs.indexed)
              if (i == current)
                Flexible(
                  child: Semantics(
                    button: true,
                    selected: true,
                    label: t.label,
                    excludeSemantics: true,
                    child: InkWell(
                      key: t.key,
                      customBorder: const StadiumBorder(),
                      onTap: () => onTap(i),
                      child: AnimatedContainer(
                        duration: const Duration(milliseconds: 200),
                        height: 48,
                        padding: const EdgeInsets.symmetric(horizontal: 18),
                        decoration: const ShapeDecoration(color: BotTokens.sand, shape: StadiumBorder()),
                        child: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Icon(t.icon, size: 20, color: BotTokens.ink),
                            const SizedBox(width: 8),
                            Flexible(
                              child: Text(
                                t.label,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: text.labelLarge?.copyWith(color: BotTokens.ink, fontSize: 14),
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
                )
              else
                Semantics(
                  button: true,
                  selected: false,
                  label: t.label,
                  excludeSemantics: true,
                  child: Tooltip(
                    message: t.label,
                    child: InkWell(
                      key: t.key,
                      customBorder: const CircleBorder(),
                      onTap: () => onTap(i),
                      child: SizedBox.square(dimension: 48, child: Icon(t.icon, size: 20, color: bot.tabIcon)),
                    ),
                  ),
                ),
          ],
        ),
      ),
    );
  }
}
