import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../api/api_exception.dart';
import '../l10n/gen/app_localizations.dart';
import '../util/validation.dart';

extension L10nContext on BuildContext {
  AppLocalizations get l10n => AppLocalizations.of(this);
}

/// A validation issue, in words.
String issueText(AppLocalizations l, Issue issue) => switch (issue.kind) {
  IssueKind.required => l.issueRequired,
  IssueKind.tooLong => l.issueTooLong(issue.max),
  IssueKind.email => l.issueEmail,
  IssueKind.passwordLength => l.issuePasswordLength,
  IssueKind.dateFormat => l.issueDateFormat,
  IssueKind.dateNotReal => l.issueDateNotReal,
  IssueKind.underage => l.issueUnderage(minAge),
  IssueKind.gender => l.issueGender,
  IssueKind.phone => l.issuePhone,
  IssueKind.country => l.issueCountry,
  IssueKind.nidaRequired => l.issueNidaRequired,
  IssueKind.nida => l.issueNida,
  IssueKind.branch => l.issueBranch,
};

/// Wraps a validator for a [FormField]: its issue, in words, or the
/// server's message for the field, until the customer changes it.
///
/// [serverError] is read when the form validates, not when it was built: a
/// screen validates again as soon as the server's answer arrives.
FormFieldValidator<T> validator<T>(
  AppLocalizations l,
  Issue? Function(T? value) check, {
  String? Function()? serverError,
}) {
  return (value) {
    final issue = check(value);
    if (issue != null) return issueText(l, issue);
    return serverError?.call();
  };
}

/// An error, in words the customer can act on.
String errorText(AppLocalizations l, Object error) {
  if (error is ApiException) {
    if (error.isNetwork) return l.networkError;
    if (error.status == 429) return l.tooManyRequests;
    return l.genericError(error.message.isEmpty ? error.code : error.message);
  }
  return l.genericError('$error');
}

void showError(BuildContext context, Object error) {
  ScaffoldMessenger.of(context)
    ..hideCurrentSnackBar()
    ..showSnackBar(SnackBar(content: Text(errorText(context.l10n, error))));
}

/// Shows an [AsyncValue]: a spinner while loading, the error with a retry
/// button, or [data].
class AsyncView<T> extends StatelessWidget {
  const AsyncView({super.key, required this.value, required this.data, required this.onRetry});

  final AsyncValue<T> value;
  final Widget Function(T data) data;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    return switch (value) {
      AsyncData(:final value) => data(value),
      AsyncError(:final error) => ErrorPanel(error: error, onRetry: onRetry),
      _ => const Center(child: CircularProgressIndicator()),
    };
  }
}

class ErrorPanel extends StatelessWidget {
  const ErrorPanel({super.key, required this.error, required this.onRetry});

  final Object error;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(24),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(Icons.cloud_off, size: 48, color: Theme.of(context).colorScheme.error),
            const SizedBox(height: 12),
            Text(errorText(context.l10n, error), textAlign: TextAlign.center),
            const SizedBox(height: 12),
            OutlinedButton(onPressed: onRetry, child: Text(context.l10n.retry)),
          ],
        ),
      ),
    );
  }
}

/// A full-width button that shows a spinner while [busy].
class BusyButton extends StatelessWidget {
  const BusyButton({super.key, required this.label, required this.onPressed, this.busy = false});

  final String label;
  final VoidCallback? onPressed;
  final bool busy;

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      width: double.infinity,
      child: FilledButton(
        onPressed: busy ? null : onPressed,
        style: FilledButton.styleFrom(minimumSize: const Size.fromHeight(52)),
        child: busy
            ? const SizedBox.square(dimension: 22, child: CircularProgressIndicator(strokeWidth: 2.5))
            : Text(label),
      ),
    );
  }
}

/// Keeps a form a comfortable width on a tablet or desktop.
class FormWidth extends StatelessWidget {
  const FormWidth({super.key, required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) {
    return Center(
      child: ConstrainedBox(constraints: const BoxConstraints(maxWidth: 560), child: child),
    );
  }
}

class SectionTitle extends StatelessWidget {
  const SectionTitle(this.text, {super.key});

  final String text;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.only(top: 20, bottom: 8),
      child: Text(text, style: Theme.of(context).textTheme.titleMedium?.copyWith(fontWeight: FontWeight.w600)),
    );
  }
}
