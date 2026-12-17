part of 'pay_screens.dart';

// Scan QR: a BOT merchant's code opens the merchant payment with the
// merchant looked up and, if the code sets one, the amount locked. With no
// camera (or none allowed), a code can be pasted instead.

class ScanScreen extends ConsumerStatefulWidget {
  const ScanScreen({super.key});

  @override
  ConsumerState<ScanScreen> createState() => _ScanScreenState();
}

class _ScanScreenState extends ConsumerState<ScanScreen> {
  final _paste = TextEditingController();
  MobileScannerController? _camera;
  String? _error;
  String? _lastBad;
  bool _done = false;

  @override
  void initState() {
    super.initState();
    if (ref.read(cameraScannerProvider)) {
      _camera = MobileScannerController(
        formats: const [BarcodeFormat.qrCode],
        detectionSpeed: DetectionSpeed.noDuplicates,
      );
    }
  }

  @override
  void dispose() {
    _paste.dispose();
    _camera?.dispose();
    super.dispose();
  }

  void _use(String raw) {
    if (_done) return;
    final code = parseTanqr(raw);
    if (code == null) {
      if (raw == _lastBad) return;
      setState(() {
        _lastBad = raw;
        _error = context.l10n.scanNotBot;
      });
      return;
    }
    _done = true;
    final amount = code.amount == null ? '' : '&amount=${code.amount}';
    context.pushReplacement('/pay/bill/MERCHANT?ref=${code.merchant}$amount');
  }

  Future<void> _fromClipboard() async {
    final data = await Clipboard.getData(Clipboard.kTextPlain);
    final text = data?.text?.trim() ?? '';
    if (text.isEmpty || !mounted) return;
    _paste.text = text;
    _use(text);
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final camera = _camera;
    return Scaffold(
      appBar: AppBar(
        title: Text(l.scanTitle),
        actions: [
          if (camera != null)
            IconButton(
              key: const Key('scan-torch'),
              tooltip: l.scanTorch,
              icon: const Icon(Icons.flashlight_on_outlined),
              onPressed: () => camera.toggleTorch(),
            ),
        ],
      ),
      body: FormWidth(
        child: ListView(
          padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
          children: [
            if (camera != null) ...[
              AspectRatio(
                aspectRatio: 1,
                child: ClipRRect(
                  borderRadius: BorderRadius.circular(24),
                  child: Stack(
                    fit: StackFit.expand,
                    children: [
                      MobileScanner(
                        controller: camera,
                        onDetect: (capture) {
                          final raw = capture.barcodes.firstOrNull?.rawValue;
                          if (raw != null) _use(raw);
                        },
                        errorBuilder: (context, _) => ColoredBox(
                          color: theme.colorScheme.surfaceContainerHighest,
                          child: Padding(
                            padding: const EdgeInsets.all(24),
                            child: Center(
                              child: Text(
                                l.scanNoCamera,
                                key: const Key('scan-no-camera'),
                                textAlign: TextAlign.center,
                              ),
                            ),
                          ),
                        ),
                      ),
                      IgnorePointer(
                        child: Center(
                          child: FractionallySizedBox(
                            widthFactor: 0.7,
                            heightFactor: 0.7,
                            child: DecoratedBox(
                              decoration: BoxDecoration(
                                border: Border.all(color: Colors.white, width: 3),
                                borderRadius: BorderRadius.circular(20),
                              ),
                            ),
                          ),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
              const SizedBox(height: 12),
              Text(l.scanHint, style: theme.textTheme.bodyMedium, textAlign: TextAlign.center),
            ] else
              NoticeCard(key: const Key('scan-no-camera'), text: l.scanNoCamera),
            if (_error != null) ...[
              const SizedBox(height: 12),
              NoticeCard(key: const Key('scan-error'), text: _error!),
            ],
            const SizedBox(height: 22),
            TextField(
              key: const Key('scan-paste'),
              controller: _paste,
              minLines: 1,
              maxLines: 3,
              decoration: InputDecoration(
                labelText: l.scanPasteLabel,
                suffixIcon: TextButton(
                  key: const Key('scan-paste-clip'),
                  onPressed: _fromClipboard,
                  child: Text(l.scanPaste),
                ),
              ),
              onChanged: (_) => setState(() => _error = null),
            ),
            const SizedBox(height: 12),
            OutlinedButton(
              key: const Key('scan-use'),
              onPressed: () {
                _lastBad = null;
                _use(_paste.text);
              },
              child: Text(l.scanUse),
            ),
          ],
        ),
      ),
    );
  }
}
