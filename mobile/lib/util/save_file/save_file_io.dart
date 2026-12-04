import 'dart:typed_data';

import 'package:share_plus/share_plus.dart';

import '../../api/models.dart';

/// Opens the share sheet with the file, from where the customer opens it in
/// a viewer or saves it.
Future<void> saveFile(DownloadedFile file) async {
  await SharePlus.instance.share(
    ShareParams(
      files: [XFile.fromData(Uint8List.fromList(file.bytes), mimeType: file.contentType, name: file.filename)],
      fileNameOverrides: [file.filename],
      subject: file.filename,
    ),
  );
}
