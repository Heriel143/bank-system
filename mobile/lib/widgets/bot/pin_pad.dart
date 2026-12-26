import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../theme.dart';
import '../common.dart';

/// Digits typed so far, for a [PinPad]. A screen clears it after a wrong try.
class PinController extends ValueNotifier<String> {
  PinController() : super('');

  void clear() => value = '';
}

/// The PIN and code entry: dots (or, for a code, boxes), then a keypad.
/// [onCompleted] runs when the last digit goes in. A hardware keyboard works
/// too, on the web and in tests.
class PinPad extends StatefulWidget {
  const PinPad({
    super.key,
    required this.controller,
    required this.onCompleted,
    this.length = 4,
    this.boxes = false,
    this.enabled = true,
    this.error,
  });

  final PinController controller;
  final ValueChanged<String> onCompleted;
  final int length;

  /// Show each digit in a box, as a code; a PIN shows only dots.
  final bool boxes;
  final bool enabled;

  /// Shown under the dots, read out when it changes.
  final String? error;

  @override
  State<PinPad> createState() => _PinPadState();
}

class _PinPadState extends State<PinPad> {
  final _focus = FocusNode(debugLabel: 'pin pad');

  @override
  void initState() {
    super.initState();
    widget.controller.addListener(_changed);
  }

  @override
  void didUpdateWidget(PinPad old) {
    super.didUpdateWidget(old);
    if (old.controller != widget.controller) {
      old.controller.removeListener(_changed);
      widget.controller.addListener(_changed);
    }
  }

  @override
  void dispose() {
    widget.controller.removeListener(_changed);
    _focus.dispose();
    super.dispose();
  }

  void _changed() => setState(() {});

  void _press(String key) {
    if (!widget.enabled) return;
    final c = widget.controller;
    if (key == 'back') {
      if (c.value.isNotEmpty) c.value = c.value.substring(0, c.value.length - 1);
      return;
    }
    if (c.value.length >= widget.length) return;
    HapticFeedback.selectionClick();
    c.value += key;
    if (c.value.length == widget.length) widget.onCompleted(c.value);
  }

  KeyEventResult _onKey(FocusNode _, KeyEvent e) {
    if (e is! KeyDownEvent && e is! KeyRepeatEvent) return KeyEventResult.ignored;
    if (e.logicalKey == LogicalKeyboardKey.backspace) {
      _press('back');
      return KeyEventResult.handled;
    }
    final ch = e.character;
    if (ch != null && RegExp(r'^[0-9]$').hasMatch(ch)) {
      _press(ch);
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final c = theme.colorScheme;
    final l = context.l10n;
    final typed = widget.controller.value;

    Widget slot(int i) {
      final filled = i < typed.length;
      if (widget.boxes) {
        final current = i == typed.length;
        return Container(
          width: 46,
          height: 56,
          margin: const EdgeInsets.symmetric(horizontal: 4),
          alignment: Alignment.center,
          decoration: BoxDecoration(
            color: theme.cardTheme.color,
            borderRadius: BorderRadius.circular(BotTokens.radiusSm),
            border: Border.all(
              color: widget.error != null ? c.error : (current ? c.onSurface : c.outlineVariant),
              width: current ? 1.5 : 1,
            ),
          ),
          child: Text(
            filled ? typed[i] : '',
            style: theme.textTheme.headlineSmall?.copyWith(fontWeight: FontWeight.w500),
          ),
        );
      }
      return Container(
        width: 20,
        height: 20,
        margin: const EdgeInsets.symmetric(horizontal: 9),
        decoration: BoxDecoration(
          shape: BoxShape.circle,
          color: filled ? (widget.error != null ? c.error : c.onSurface) : Colors.transparent,
          border: Border.all(color: widget.error != null ? c.error : c.onSurface, width: 2),
        ),
      );
    }

    Widget key(String k) {
      final back = k == 'back';
      return Expanded(
        child: Padding(
          padding: const EdgeInsets.all(4),
          child: Semantics(
            button: true,
            label: back ? l.keypadDelete : k,
            excludeSemantics: true,
            child: Material(
              color: back ? Colors.transparent : theme.cardTheme.color?.withValues(alpha: 0.6),
              shape: const StadiumBorder(),
              child: InkWell(
                key: Key('pin-$k'),
                customBorder: const StadiumBorder(),
                onTap: widget.enabled ? () => _press(k) : null,
                child: SizedBox(
                  height: 60,
                  child: Center(
                    child: back
                        ? const Icon(Icons.backspace_outlined, size: 24)
                        : Text(k, style: theme.textTheme.headlineMedium?.copyWith(fontWeight: FontWeight.w400)),
                  ),
                ),
              ),
            ),
          ),
        ),
      );
    }

    return Focus(
      focusNode: _focus,
      autofocus: true,
      onKeyEvent: _onKey,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Semantics(
            liveRegion: true,
            label: l.pinEntered(typed.length, widget.length),
            child: ExcludeSemantics(
              child: Row(
                mainAxisAlignment: MainAxisAlignment.center,
                children: [for (var i = 0; i < widget.length; i++) slot(i)],
              ),
            ),
          ),
          SizedBox(
            height: 48,
            child: Center(
              child: widget.error == null
                  ? null
                  : Semantics(
                      liveRegion: true,
                      child: Text(
                        widget.error!,
                        key: const Key('pin-error'),
                        textAlign: TextAlign.center,
                        style: theme.textTheme.bodySmall?.copyWith(color: c.error),
                      ),
                    ),
            ),
          ),
          for (final row in const [
            ['1', '2', '3'],
            ['4', '5', '6'],
            ['7', '8', '9'],
          ])
            Row(children: [for (final k in row) key(k)]),
          Row(
            children: [
              const Expanded(child: SizedBox()),
              key('0'),
              key('back'),
            ],
          ),
        ],
      ),
    );
  }
}
