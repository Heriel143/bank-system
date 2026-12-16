import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:image_picker/image_picker.dart';

import '../api/api_exception.dart';
import '../api/models.dart';
import '../l10n/gen/app_localizations.dart';
import '../state/providers.dart';
import '../theme.dart';
import '../widgets/bot/bot.dart';
import '../widgets/common.dart';
import 'auth_screens.dart';
import 'profile_screen.dart';

/// Takes or chooses a photo of a document. Tests swap in their own.
abstract class DocumentPicker {
  bool get canUseCamera;

  /// The picked file, or null if the customer changed their mind.
  Future<DocumentFile?> pick({required bool camera, required bool selfie});
}

class ImagePickerDocumentPicker implements DocumentPicker {
  final _picker = ImagePicker();

  @override
  bool get canUseCamera => _picker.supportsImageSource(ImageSource.camera);

  @override
  Future<DocumentFile?> pick({required bool camera, required bool selfie}) async {
    final file = await _picker.pickImage(
      source: camera ? ImageSource.camera : ImageSource.gallery,
      preferredCameraDevice: selfie ? CameraDevice.front : CameraDevice.rear,
      // Sharp enough to read an ID card, and well under 5 MiB.
      maxWidth: 2000,
      maxHeight: 2000,
      imageQuality: 85,
    );
    if (file == null) return null;
    return DocumentFile(bytes: await file.readAsBytes(), filename: file.name);
  }
}

final documentPickerProvider = Provider<DocumentPicker>((ref) => ImagePickerDocumentPicker());

String documentTypeName(AppLocalizations l, DocumentType t) => switch (t) {
  DocumentType.nationalId => l.docNationalId,
  DocumentType.passport => l.docPassport,
  DocumentType.drivingLicence => l.docDrivingLicence,
  DocumentType.selfie => l.docSelfie,
  DocumentType.proofOfAddress => l.docProofOfAddress,
};

/// The ID document and selfie KYC needs, and an optional proof of address;
/// then submits the application.
class DocumentsScreen extends ConsumerStatefulWidget {
  const DocumentsScreen({super.key});

  @override
  ConsumerState<DocumentsScreen> createState() => _DocumentsScreenState();
}

class _DocumentsScreenState extends ConsumerState<DocumentsScreen> {
  DocumentType _idType = DocumentType.nationalId;
  DocumentType? _uploading;
  bool _submitting = false;

  Future<void> _upload(DocumentType type, {required bool camera}) async {
    final l = context.l10n;
    final messenger = ScaffoldMessenger.of(context);
    final file = await ref.read(documentPickerProvider).pick(camera: camera, selfie: type == DocumentType.selfie);
    if (file == null || !mounted) return;
    if (file.tooLarge) {
      messenger.showSnackBar(SnackBar(content: Text(l.fileTooLarge)));
      return;
    }
    setState(() => _uploading = type);
    try {
      await ref.read(apiProvider).uploadDocument(type, file);
      ref.invalidate(documentsProvider);
    } on ApiException catch (e) {
      if (mounted) showError(context, e);
    } finally {
      if (mounted) setState(() => _uploading = null);
    }
  }

  Future<void> _submit() async {
    setState(() => _submitting = true);
    try {
      await ref.read(apiProvider).submitKyc();
      ref.invalidate(customerProvider);
      if (mounted) context.go('/kyc');
    } on ApiException catch (e) {
      if (mounted) showError(context, e);
    } finally {
      if (mounted) setState(() => _submitting = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final docs = ref.watch(documentsProvider);
    final status = ref.watch(customerProvider).value?.status;
    final pending = status == null || status == CustomerStatus.pendingKyc || status == CustomerStatus.rejected;
    return Scaffold(
      appBar: AppBar(title: Text(l.documentsTitle), actions: const [LanguageMenu(), SignOutButton()]),
      body: AsyncView(
        value: docs,
        onRetry: () => ref.invalidate(documentsProvider),
        data: (docs) {
          // The newest of each type is the one that counts.
          final latest = <DocumentType, KycDocument>{};
          for (final d in docs) {
            final t = d.type;
            if (t != null && (latest[t] == null || d.uploadedAt.isAfter(latest[t]!.uploadedAt))) latest[t] = d;
          }
          final idDoc = DocumentType.identity.map((t) => latest[t]).nonNulls.firstOrNull;
          final ready = idDoc != null && latest[DocumentType.selfie] != null;
          return FormWidth(
            child: ListView(
              padding: const EdgeInsets.fromLTRB(20, 4, 20, 32),
              children: [
                if (pending) ...[
                  Text(l.stepOf(3, 3), style: Theme.of(context).textTheme.labelLarge),
                  const SizedBox(height: 6),
                  ClipRRect(
                    borderRadius: BorderRadius.circular(3),
                    child: const LinearProgressIndicator(value: 1, minHeight: 4),
                  ),
                  const SizedBox(height: 16),
                ],
                Text(l.documentsIntro, style: Theme.of(context).textTheme.bodyLarge),
                const SizedBox(height: 16),
                _DocumentCard(
                  key: const Key('doc-identity'),
                  icon: Icons.badge_outlined,
                  title: l.idDocument,
                  body: l.idDocumentBody,
                  uploaded: idDoc,
                  busy: DocumentType.identity.contains(_uploading),
                  extra: Wrap(
                    spacing: 8,
                    children: [
                      for (final t in DocumentType.identity)
                        ChoiceChip(
                          label: Text(documentTypeName(l, t)),
                          selected: _idType == t,
                          onSelected: (_) => setState(() => _idType = t),
                        ),
                    ],
                  ),
                  onPick: (camera) => _upload(_idType, camera: camera),
                ),
                _DocumentCard(
                  key: const Key('doc-selfie'),
                  icon: Icons.face_outlined,
                  title: l.selfie,
                  body: l.selfieBody,
                  uploaded: latest[DocumentType.selfie],
                  busy: _uploading == DocumentType.selfie,
                  onPick: (camera) => _upload(DocumentType.selfie, camera: camera),
                ),
                _DocumentCard(
                  key: const Key('doc-address'),
                  icon: Icons.home_outlined,
                  title: l.proofOfAddress,
                  body: l.proofOfAddressBody,
                  uploaded: latest[DocumentType.proofOfAddress],
                  busy: _uploading == DocumentType.proofOfAddress,
                  onPick: (camera) => _upload(DocumentType.proofOfAddress, camera: camera),
                ),
                const SizedBox(height: 16),
                if (!ready)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 12),
                    child: Text(l.submitNeeds, textAlign: TextAlign.center),
                  ),
                BusyButton(
                  key: const Key('submit-kyc'),
                  label: l.submitForReview,
                  busy: _submitting,
                  onPressed: ready && _uploading == null ? _submit : null,
                ),
                const SizedBox(height: 8),
                TextButton(onPressed: () => context.go('/profile/details'), child: Text(l.editProfile)),
              ],
            ),
          );
        },
      ),
    );
  }
}

class _DocumentCard extends ConsumerWidget {
  const _DocumentCard({
    super.key,
    required this.icon,
    required this.title,
    required this.body,
    required this.uploaded,
    required this.busy,
    required this.onPick,
    this.extra,
  });

  final IconData icon;
  final String title;
  final String body;
  final KycDocument? uploaded;
  final bool busy;
  final void Function(bool camera) onPick;
  final Widget? extra;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final done = uploaded != null;
    final camera = ref.watch(documentPickerProvider).canUseCamera;
    return Padding(
      padding: const EdgeInsets.only(bottom: 12),
      child: SolidCard(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Container(
                  width: 40,
                  height: 40,
                  decoration: BoxDecoration(
                    color: theme.colorScheme.surfaceContainerHighest,
                    borderRadius: BorderRadius.circular(BotTokens.radiusSm),
                  ),
                  child: Icon(icon, size: 20),
                ),
                const SizedBox(width: 12),
                Expanded(child: Text(title, style: theme.textTheme.titleMedium)),
                if (busy)
                  const SizedBox.square(dimension: 20, child: CircularProgressIndicator(strokeWidth: 2))
                else
                  StatusPill(done ? l.uploaded : l.toDo, tone: done ? PillTone.sage : PillTone.peach),
              ],
            ),
            const SizedBox(height: 6),
            Text(body, style: theme.textTheme.bodyMedium),
            const SizedBox(height: 4),
            Text(
              busy
                  ? l.uploading
                  : done
                  ? '${l.uploaded}: ${documentTypeName(l, uploaded!.type!)}'
                  : l.notUploaded,
              style: theme.textTheme.labelMedium?.copyWith(color: theme.colorScheme.onSurfaceVariant),
            ),
            if (extra != null) ...[const SizedBox(height: 8), extra!],
            const SizedBox(height: 8),
            Wrap(
              spacing: 8,
              children: [
                if (camera)
                  OutlinedButton.icon(
                    onPressed: busy ? null : () => onPick(true),
                    icon: const Icon(Icons.photo_camera_outlined),
                    label: Text(l.takePhoto),
                  ),
                OutlinedButton.icon(
                  key: const Key('gallery'),
                  onPressed: busy ? null : () => onPick(false),
                  icon: const Icon(Icons.photo_library_outlined),
                  label: Text(done ? l.replace : l.chooseFile),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}
