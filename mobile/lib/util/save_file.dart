import '../api/models.dart';
import 'save_file/save_file_io.dart' if (dart.library.js_interop) 'save_file/save_file_web.dart' as impl;

/// Hands a file to the customer: a browser download on the web, the share
/// sheet (open in a PDF viewer, save to Files, send) on a phone.
abstract class FileSaver {
  Future<void> save(DownloadedFile file);
}

class PlatformFileSaver implements FileSaver {
  const PlatformFileSaver();

  @override
  Future<void> save(DownloadedFile file) => impl.saveFile(file);
}
