import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../api/api_exception.dart';
import '../l10n/gen/app_localizations.dart';
import '../theme/tokens.dart';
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
  IssueKind.accountNumber => l.issueAccountNumber,
  IssueKind.pinFormat => l.issuePinFormat,
  IssueKind.weakPin => l.issueWeakPin,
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

/// The server's objection to one field, in the customer's language when the
/// server gave a reason the app knows, and in the server's words otherwise.
String serverFieldText(AppLocalizations l, String field, String? code, String message) => switch (code) {
  'required' when field == 'home_branch_id' => l.issueBranch,
  'required' => l.issueRequired,
  'too_long' => l.issueTooLong(field == 'street' ? 200 : 100),
  'invalid_date' => l.issueDateFormat,
  'not_a_birth_date' => l.issueDateNotReal,
  'too_young' => l.issueUnderage(minAge),
  'invalid_gender' => l.issueGender,
  'invalid_phone' => l.issuePhone,
  'invalid_country' => l.issueCountry,
  'nida_required' => l.issueNidaRequired,
  'invalid_nida' => l.issueNida,
  'invalid_email' => l.issueEmail,
  'password_length' => l.issuePasswordLength,
  'phone_taken' => l.issuePhoneTaken,
  'nida_taken' => l.issueNidaTaken,
  'invalid_account_number' => l.issueAccountNumber,
  'recipient_not_found' => l.issueRecipientNotFound,
  'same_account' => l.issueSameAccount,
  'currency_mismatch' => l.issueCurrencyMismatch,
  'invalid_amount' => l.issueAmount,
  'invalid_month' => l.issueMonth,
  'out_of_range' => l.issueOutOfRange,
  'invalid' when field == 'amount' || field == 'monthly_income' => l.issueAmount,
  'pin_format' => l.issuePinFormat,
  'weak_pin' => l.issueWeakPin,
  'not_found' when field == 'repayment_account_id' => l.issueLoanAccount,
  'payee_not_found' => l.issuePayeeNotFound,
  'invalid_account' => l.issuePayeeAccount,
  'invalid_reference' => l.issueReference,
  'unknown_institution' => l.issueInstitution,
  'bill_not_found' => l.issueBillNotFound,
  'invalid_control_number' => l.issueControlNumber,
  'bill_amount' => l.issueBillExact,
  'more_than_due' => l.issueMoreThanDue,
  'biller_amount' => l.issueBillerAmount,
  'above_max' => l.issueAboveMax,
  'amount_step' => l.issueCashStep,
  'cash_range' => l.issueCashRange,
  'in_past' => l.issueStartInPast,
  'same_customer' => l.issueAskYourself,
  'before_start' => l.issueEndBeforeStart,
  'never_due' => l.issueNeverDue,
  _ => message,
};

/// The server's objections, by field, in words for the form.
Map<String, String> serverFieldErrors(AppLocalizations l, ApiException e) => {
  for (final MapEntry(:key, :value) in e.fields.entries) key: serverFieldText(l, key, e.fieldCodes[key], value),
};

/// An error, in words the customer can act on.
String errorText(AppLocalizations l, Object error) {
  if (error is ApiException) {
    if (error.isNetwork) return l.networkError;
    if (error.code == 'assistant_busy') return l.errAssistantBusy;
    if (error.status == 429) return l.tooManyRequests;
    switch (error.code) {
      case 'kyc_documents_missing':
        return l.errDocumentsMissing;
      case 'document_too_large':
        return l.fileTooLarge;
      case 'document_unsupported':
        return l.errDocumentUnsupported;
      case 'customer_not_active':
        return l.errCustomerNotActive;
      case 'invalid_status_change':
        return l.errStatusChange;
      case 'branch_closed':
        return l.errBranchClosed;
      case 'insufficient_funds':
        return l.errInsufficientFunds;
      case 'min_balance':
        return l.errMinBalance;
      case 'transfer_limit':
        return l.errTransferLimit;
      case 'own_limit':
        return l.errOwnLimit;
      case 'daily_limit':
        return l.errDailyCash;
      case 'too_many_cash_codes':
        return l.errTooManyCashCodes;
      case 'too_many_requests':
        return l.errTooManyRequests;
      case 'request_not_pending':
        return l.errRequestNotPending;
      case 'request_mismatch':
        return l.errRequestMismatch;
      case 'too_many_orders':
        return l.errTooManyOrders;
      case 'order_status':
        return l.errOrderStatus;
      case 'code_not_open':
        return l.errCodeNotOpen;
      case 'card_not_offered':
        return l.errCardNotOffered;
      case 'card_exists':
        return l.errCardExists;
      case 'card_not_ready':
        return l.errCardNotReady;
      case 'card_closed':
        return l.errCardClosed;
      case 'last4_wrong':
        return l.errLast4Wrong;
      case 'cards_unavailable':
        return l.errCardsUnavailable;
      case 'not_offered':
        return l.errNotOffered;
      case 'payment_review':
        return l.errPaymentReview;
      case 'rails_unavailable':
        return l.errRailsUnavailable;
      case 'bill_paid':
        return l.errBillPaid;
      case 'bill_expired':
        return l.errBillExpired;
      case 'risk_denied':
        return l.errRiskDenied;
      case 'account_dormant':
        return l.errAccountDormant;
      case 'recipient_unavailable':
        return l.errRecipientUnavailable;
      case 'account_not_active':
        return l.errAccountNotActive;
      case 'loan_not_active':
        return l.errLoanNotActive;
      case 'loan_busy':
        return l.errLoanBusy;
      case 'nothing_owed':
        return l.errNothingOwed;
      case 'more_than_owed':
        return l.errMoreThanOwed;
      case 'payoff_amount':
        return l.errPayoffAmount;
      case 'repayment_account_currency':
        return l.errRepaymentAccountCurrency;
      case 'invalid_application_status':
        return l.errApplicationStatus;
      case 'idempotency_key_reused':
        return l.errRepaymentKeyReused;
      // Signing in with a PIN, and checking a phone.
      case 'details_mismatch':
        return l.errDetailsMismatch;
      case 'too_many_codes':
        return l.errTooManyCodes;
      case 'resend_too_soon':
        return l.errResendTooSoon(error.details['retry_after'] ?? 60);
      case 'wrong_code':
        return l.errWrongCode(error.details['tries_left'] ?? 0);
      case 'code_expired':
        return l.errCodeExpired;
      case 'code_used':
        return l.errCodeUsed;
      case 'too_many_tries':
        return l.errTooManyTries;
      case 'wrong_pin':
        return l.errWrongPin(error.details['tries_left'] ?? 0);
      case 'pin_not_set':
        return l.errPinNotSet;
      case 'device_not_trusted':
        return l.errDeviceNotTrusted;
      case 'use_pin':
        return l.errUsePin;
      case 'too_many_attempts':
        return l.errTooManyAttempts;
      case 'confirm_required':
        return l.errConfirmRequired;
      case 'biometric_off':
        return l.errBiometricOff;
      case 'reply_in_progress':
        return l.errReplyInProgress;
      case 'conversation_closed':
        return l.errConversationClosed;
      case 'model_unavailable':
        return l.assistantResting;
    }
    // The app's own mistake, not the customer's: sending again makes a new key.
    if (error.fields.containsKey('idempotency_key')) return l.errTransferIncomplete;
    // A refusal of one field, with nothing to show it next to: the field's
    // reason alone, in words.
    if (error.fields.length == 1) {
      final MapEntry(:key, :value) = error.fields.entries.single;
      return serverFieldText(l, key, error.fieldCodes[key], value);
    }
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

/// Something didn't load: offline or not, what happened, and Try again.
class ErrorPanel extends StatelessWidget {
  const ErrorPanel({super.key, required this.error, required this.onRetry});

  final Object error;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final offline = error is ApiException && (error as ApiException).isNetwork;
    final pill = context.bot.overdue;
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(24),
        child: Column(
          key: Key(offline ? 'offline' : 'load-error'),
          mainAxisSize: MainAxisSize.min,
          children: [
            Container(
              width: 64,
              height: 64,
              decoration: BoxDecoration(color: pill.background, shape: BoxShape.circle),
              child: Icon(offline ? Icons.wifi_off : Icons.cloud_off, size: 28, color: pill.foreground),
            ),
            const SizedBox(height: 16),
            Semantics(
              header: true,
              child: Text(
                offline ? l.offlineTitle : l.errorTitle,
                style: theme.textTheme.titleLarge,
                textAlign: TextAlign.center,
              ),
            ),
            const SizedBox(height: 6),
            Text(
              errorText(l, error),
              textAlign: TextAlign.center,
              style: theme.textTheme.bodyMedium?.copyWith(color: theme.colorScheme.onSurfaceVariant),
            ),
            const SizedBox(height: 16),
            OutlinedButton.icon(
              key: const Key('retry'),
              onPressed: onRetry,
              icon: const Icon(Icons.refresh, size: 18),
              label: Text(l.retry),
            ),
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

/// A label and its value on one line, the value on the right.
class ValueRow extends StatelessWidget {
  const ValueRow({super.key, required this.label, required this.value, this.valueKey, this.strong = false});

  final String label;
  final String value;
  final Key? valueKey;
  final bool strong;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final style = strong
        ? theme.textTheme.titleMedium?.copyWith(fontWeight: FontWeight.w700)
        : theme.textTheme.bodyLarge;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 3),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Expanded(child: Text(label, style: strong ? style : theme.textTheme.bodyMedium)),
          const SizedBox(width: 12),
          Expanded(
            flex: 2,
            child: Text(value, key: valueKey, style: style, textAlign: TextAlign.end),
          ),
        ],
      ),
    );
  }
}

/// A coloured card with an icon and a message: a warning, or an error.
class NoticeCard extends StatelessWidget {
  const NoticeCard({super.key, required this.text, this.icon = Icons.error_outline, this.error = true});

  final String text;
  final IconData icon;

  /// An error's colours, or a quieter note's.
  final bool error;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final bg = error ? scheme.errorContainer : scheme.secondaryContainer;
    final fg = error ? scheme.onErrorContainer : scheme.onSecondaryContainer;
    return Card(
      color: bg,
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Row(
          children: [
            Icon(icon, color: fg),
            const SizedBox(width: 12),
            Expanded(
              child: Text(text, style: TextStyle(color: fg)),
            ),
          ],
        ),
      ),
    );
  }
}
