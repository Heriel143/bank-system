import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../api/models.dart';
import '../l10n/gen/app_localizations.dart';
import '../state/providers.dart';
import '../widgets/common.dart';
import 'auth_screens.dart';
import 'profile_screen.dart';

/// Decides where a signed-in customer belongs: the profile form if they have
/// no profile, home once they're active, and their application otherwise.
class GateScreen extends ConsumerWidget {
  const GateScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final customer = ref.watch(customerProvider);
    if (customer case AsyncData(:final value)) {
      final to = switch (value?.status) {
        null => '/profile',
        CustomerStatus.active => '/home',
        _ => '/kyc',
      };
      // Navigating is for after the frame, never during a build.
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (context.mounted) context.go(to);
      });
    }
    return Scaffold(
      appBar: AppBar(actions: const [SignOutButton()]),
      body: customer.hasError
          ? ErrorPanel(error: customer.error!, onRetry: () => ref.invalidate(customerProvider))
          : const Center(child: CircularProgressIndicator()),
    );
  }
}

class _StatusText {
  const _StatusText(this.icon, this.title, this.body);
  final IconData icon;
  final String title;
  final String body;
}

_StatusText _describe(AppLocalizations l, Customer c) => switch (c.status) {
  CustomerStatus.pendingKyc when c.askedForMore => _StatusText(
    Icons.assignment_late_outlined,
    l.kycMoreInfoTitle,
    l.kycMoreInfoBody,
  ),
  CustomerStatus.pendingKyc => _StatusText(Icons.edit_note, l.kycPendingTitle, l.kycPendingBody),
  CustomerStatus.kycSubmitted => _StatusText(Icons.hourglass_top, l.kycSubmittedTitle, l.kycSubmittedBody),
  CustomerStatus.active => _StatusText(Icons.verified, l.kycActiveTitle, l.kycActiveBody),
  CustomerStatus.rejected => _StatusText(Icons.report_outlined, l.kycRejectedTitle, l.kycRejectedBody),
  CustomerStatus.suspended => _StatusText(Icons.pause_circle_outline, l.kycSuspendedTitle, l.kycSuspendedBody),
  CustomerStatus.closed => _StatusText(Icons.block, l.kycClosedTitle, l.kycClosedBody),
  CustomerStatus.unknown => _StatusText(Icons.help_outline, l.kycUnknownTitle, l.kycUnknownBody),
};

/// Where the customer's application stands, what that means, and what they
/// can do next.
class KycScreen extends ConsumerWidget {
  const KycScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final customer = ref.watch(customerProvider);
    return Scaffold(
      appBar: AppBar(
        title: Text(l.kycTitle),
        actions: [
          IconButton(
            icon: const Icon(Icons.refresh),
            tooltip: l.refresh,
            onPressed: () => ref.invalidate(customerProvider),
          ),
          const LanguageMenu(),
          const SignOutButton(),
        ],
      ),
      body: AsyncView(
        value: customer,
        onRetry: () => ref.invalidate(customerProvider),
        data: (c) {
          if (c == null) {
            return Center(
              child: FilledButton(onPressed: () => context.go('/profile'), child: Text(l.continueLabel)),
            );
          }
          return RefreshIndicator(
            onRefresh: () => ref.refresh(customerProvider.future),
            child: FormWidth(child: _StatusView(customer: c)),
          );
        },
      ),
    );
  }
}

class _StatusView extends StatelessWidget {
  const _StatusView({required this.customer});

  final Customer customer;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final status = customer.status;
    final text = _describe(l, customer);
    final review = customer.latestReview;
    final showReason =
        review != null && review.reason.isNotEmpty && (status == CustomerStatus.rejected || customer.askedForMore);
    final bad =
        status == CustomerStatus.rejected ||
        status == CustomerStatus.suspended ||
        status == CustomerStatus.closed ||
        customer.askedForMore;
    final color = bad ? theme.colorScheme.error : theme.colorScheme.primary;
    return ListView(
      physics: const AlwaysScrollableScrollPhysics(),
      padding: const EdgeInsets.all(24),
      children: [
        Icon(text.icon, size: 64, color: color),
        const SizedBox(height: 16),
        Text(
          text.title,
          key: const Key('kyc-title'),
          textAlign: TextAlign.center,
          style: theme.textTheme.headlineSmall?.copyWith(color: color),
        ),
        const SizedBox(height: 12),
        Text(text.body, textAlign: TextAlign.center, style: theme.textTheme.bodyLarge),
        if (showReason) ...[
          const SizedBox(height: 16),
          Card(
            key: const Key('kyc-reason'),
            color: theme.colorScheme.errorContainer,
            child: Padding(
              padding: const EdgeInsets.all(16),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    l.kycReason,
                    style: theme.textTheme.labelLarge?.copyWith(color: theme.colorScheme.onErrorContainer),
                  ),
                  const SizedBox(height: 4),
                  Text(
                    review.reason,
                    style: theme.textTheme.bodyLarge?.copyWith(color: theme.colorScheme.onErrorContainer),
                  ),
                ],
              ),
            ),
          ),
        ],
        if (customer.customerNumber.isNotEmpty) ...[
          const SizedBox(height: 12),
          Text(
            l.customerNumber(customer.customerNumber),
            textAlign: TextAlign.center,
            style: theme.textTheme.labelLarge,
          ),
        ],
        const SizedBox(height: 24),
        _Steps(status: status),
        const SizedBox(height: 24),
        ..._actions(context, status),
      ],
    );
  }

  List<Widget> _actions(BuildContext context, CustomerStatus status) {
    final l = context.l10n;
    return switch (status) {
      CustomerStatus.active => [BusyButton(label: l.goToAccounts, onPressed: () => context.go('/home'))],
      CustomerStatus.pendingKyc || CustomerStatus.rejected => [
        BusyButton(key: const Key('kyc-documents'), label: l.addDocuments, onPressed: () => context.go('/documents')),
        const SizedBox(height: 8),
        OutlinedButton(
          onPressed: () => context.go('/profile'),
          style: OutlinedButton.styleFrom(minimumSize: const Size.fromHeight(52)),
          child: Text(l.editProfile),
        ),
      ],
      _ => const [],
    };
  }
}

/// The three steps of onboarding, and how far the customer has come.
class _Steps extends StatelessWidget {
  const _Steps({required this.status});

  final CustomerStatus status;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final submitted = status != CustomerStatus.pendingKyc && status != CustomerStatus.rejected;
    final reviewed = status == CustomerStatus.active || status == CustomerStatus.suspended;
    Widget step(String label, bool done, bool current) => ListTile(
      dense: true,
      leading: Icon(
        done ? Icons.check_circle : (current ? Icons.radio_button_checked : Icons.radio_button_unchecked),
        color: done || current ? theme.colorScheme.primary : theme.colorScheme.outline,
      ),
      title: Text(label, style: current ? const TextStyle(fontWeight: FontWeight.w600) : null),
    );
    return Card(
      child: Column(
        children: [
          step(l.stepDetails, true, false),
          step(l.stepDocuments, submitted, !submitted),
          step(l.stepReview, reviewed, submitted && !reviewed),
        ],
      ),
    );
  }
}
