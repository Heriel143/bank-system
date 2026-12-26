import 'dart:js_interop';
import 'dart:typed_data';

import 'package:web/web.dart' as web;

import '../../api/models.dart';

/// Downloads the file, as the browser downloads any other.
Future<void> saveFile(DownloadedFile file) async {
  final blob = web.Blob([Uint8List.fromList(file.bytes).toJS].toJS, web.BlobPropertyBag(type: file.contentType));
  final url = web.URL.createObjectURL(blob);
  final a = web.HTMLAnchorElement()
    ..href = url
    ..download = file.filename
    ..style.display = 'none';
  web.document.body!.append(a);
  a.click();
  a.remove();
  // Give the browser a moment to start the download before letting go.
  await Future<void>.delayed(const Duration(seconds: 1));
  web.URL.revokeObjectURL(url);
}
