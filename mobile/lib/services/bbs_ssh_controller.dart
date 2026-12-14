import 'dart:async';
import 'dart:convert';

import 'package:dartssh2/dartssh2.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:xterm/xterm.dart';

import 'ssh_key_service.dart';

enum BbsConnectionStatus {
  disconnected,
  connecting,
  connected,
  error,
}

class BbsSshController extends ChangeNotifier {
  BbsSshController({
    FlutterSecureStorage? storage,
  }) : _storage = storage ?? const FlutterSecureStorage() {
    terminal = Terminal(maxLines: 5000);
    terminal.onOutput = _handleTerminalOutput;
    terminal.onResize = _handleTerminalResize;
  }

  final FlutterSecureStorage _storage;
  late final Terminal terminal;

  SSHClient? _client;
  SSHSession? _shell;
  StreamSubscription<Uint8List>? _stdoutSub;
  StreamSubscription<Uint8List>? _stderrSub;

  BbsConnectionStatus _status = BbsConnectionStatus.disconnected;
  BbsConnectionStatus get status => _status;

  String? _errorMessage;
  String? get errorMessage => _errorMessage;

  bool _disposed = false;

  static String _knownHostStorageKey(String host, int port) =>
      'known_host_${host.trim().toLowerCase()}:$port';

  Future<void> clearTrustedHost(String host, int port) async {
    await _storage.delete(key: _knownHostStorageKey(host, port));
  }

  Future<void> connect({
    required String host,
    required int port,
    required MobileSshIdentity identity,
  }) async {
    await disconnect(quiet: true);
    if (_disposed) return;

    _status = BbsConnectionStatus.connecting;
    _errorMessage = null;
    notifyListeners();

    final cleanHost = host.trim();
    terminal.write('\r\nATDT 01410 DIALUP-BBS\r\n');

    try {
      final socket = await SSHSocket.connect(
        cleanHost,
        port,
        timeout: const Duration(seconds: 10),
      );

      final client = SSHClient(
        socket,
        username: 'bbs',
        identities: identity.keyPairs,
        onVerifyHostKey: (keyType, fingerprint) async {
          final fpB64 = base64Encode(fingerprint);
          final storageKey = _knownHostStorageKey(cleanHost, port);
          final stored = await _storage.read(key: storageKey);
          if (stored == null) {
            await _storage.write(key: storageKey, value: fpB64);
            return true;
          }
          if (stored != fpB64) {
            _errorMessage =
                '서버 호스트 키가 변경되었습니다 ($keyType). 보안상 접속을 차단했습니다. '
                '설정(⚙)에서 [호스트 키 초기화] 후 다시 연결하세요.';
            return false;
          }
          return true;
        },
        onUserInfoRequest: (request) =>
            List<String>.filled(request.prompts.length, ''),
      );
      _client = client;

      await client.authenticated;

      final initWidth = terminal.viewWidth > 0 ? terminal.viewWidth : 40;
      final initHeight = terminal.viewHeight > 0 ? terminal.viewHeight : 22;
      final shell = await client.shell(
        pty: SSHPtyConfig(
          type: 'xterm-256color',
          width: initWidth,
          height: initHeight,
        ),
      );
      _shell = shell;

      const outDecoder = Utf8Decoder(allowMalformed: true);
      const errDecoder = Utf8Decoder(allowMalformed: true);

      _stdoutSub = shell.stdout.listen((chunk) {
        if (!_disposed) {
          terminal.write(outDecoder.convert(chunk));
        }
      });
      _stderrSub = shell.stderr.listen((chunk) {
        if (!_disposed) {
          terminal.write(errDecoder.convert(chunk));
        }
      });

      unawaited(shell.done.then((_) {
        if (_disposed) return;
        if (_status == BbsConnectionStatus.connected) {
          _status = BbsConnectionStatus.disconnected;
          terminal.write('\r\n[연결 종료됨]\r\n');
          notifyListeners();
        }
      }));

      _status = BbsConnectionStatus.connected;
      notifyListeners();
    } catch (e) {
      if (_disposed) return;
      _status = BbsConnectionStatus.error;
      _errorMessage ??= e.toString();
      terminal.write('\r\n[접속 오류] $_errorMessage\r\n');
      notifyListeners();
      await _cleanupTransport();
    }
  }

  void _handleTerminalOutput(String data) {
    final shell = _shell;
    if (shell == null || _status != BbsConnectionStatus.connected) {
      return;
    }
    shell.write(Uint8List.fromList(utf8.encode(data)));
  }

  void _handleTerminalResize(
    int width,
    int height,
    int pixelWidth,
    int pixelHeight,
  ) {
    final shell = _shell;
    if (shell == null || _status != BbsConnectionStatus.connected) {
      return;
    }
    shell.resizeTerminal(width, height, pixelWidth, pixelHeight);
  }

  void sendLine(String command) {
    sendRaw('$command\r');
  }

  void sendRaw(String raw) {
    final shell = _shell;
    if (shell == null || _status != BbsConnectionStatus.connected) {
      return;
    }
    shell.write(Uint8List.fromList(utf8.encode(raw)));
  }

  Future<void> disconnect({bool quiet = false}) async {
    await _cleanupTransport();
    if (_disposed) return;
    _status = BbsConnectionStatus.disconnected;
    if (!quiet) {
      terminal.write('\r\nNO CARRIER\r\n');
    }
    notifyListeners();
  }

  Future<void> _cleanupTransport() async {
    await _stdoutSub?.cancel();
    _stdoutSub = null;
    await _stderrSub?.cancel();
    _stderrSub = null;
    try {
      _shell?.close();
    } catch (_) {}
    _shell = null;
    try {
      _client?.close();
    } catch (_) {}
    _client = null;
  }

  @override
  void dispose() {
    _disposed = true;
    unawaited(_cleanupTransport());
    super.dispose();
  }
}
