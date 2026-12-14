import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:xterm/xterm.dart';

import '../config/bbs_server_config.dart';
import '../services/bbs_ssh_controller.dart';
import '../services/ssh_key_service.dart';
import '../theme/retro_terminal_theme.dart';

class TerminalScreen extends StatefulWidget {
  const TerminalScreen({
    super.key,
    this.autoConnect = true,
    this.controller,
    this.keyService,
    this.storage,
    this.initialIdentity,
  });

  final bool autoConnect;
  final BbsSshController? controller;
  final SshKeyService? keyService;
  final FlutterSecureStorage? storage;
  final MobileSshIdentity? initialIdentity;

  @override
  State<TerminalScreen> createState() => _TerminalScreenState();
}

class _TerminalScreenState extends State<TerminalScreen> {
  static const _themeKey = 'pref_theme';
  static const _fontSizeKey = 'pref_font_size';

  late final BbsSshController _controller;
  late final bool _ownsController;
  late final SshKeyService _keyService;
  late final FlutterSecureStorage _storage;

  RetroThemeId _themeId = RetroThemeId.green;
  double _fontSize = 13.0;
  MobileSshIdentity? _identity;

  @override
  void initState() {
    super.initState();
    _ownsController = widget.controller == null;
    _controller = widget.controller ?? BbsSshController();
    _storage = widget.storage ?? const FlutterSecureStorage();
    _keyService = widget.keyService ?? SshKeyService(storage: _storage);
    _identity = widget.initialIdentity;
    unawaited(_bootstrap());
  }

  Future<void> _bootstrap() async {
    try {
      final savedTheme = await _storage.read(key: _themeKey);
      final savedFontSize = await _storage.read(key: _fontSizeKey);
      if (mounted) {
        setState(() {
          _themeId = RetroThemeId.fromStorageKey(savedTheme);
          final parsed = double.tryParse(savedFontSize ?? '');
          if (parsed != null && parsed >= 10 && parsed <= 20) {
            _fontSize = parsed;
          }
        });
      }
    } catch (_) {
      // Ignore storage read errors in environments without secure storage plugin.
    }

    var identity = _identity;
    if (identity == null) {
      identity = await _keyService.loadOrCreateIdentity();
      if (!mounted) return;
      setState(() {
        _identity = identity;
      });
    }

    if (widget.autoConnect) {
      await _startConnection();
    }
  }

  Future<void> _startConnection() async {
    var identity = _identity;
    if (identity == null) {
      identity = await _keyService.loadOrCreateIdentity();
      if (!mounted) return;
      setState(() {
        _identity = identity;
      });
    }
    await _controller.connect(
      host: BbsServerConfig.host,
      port: BbsServerConfig.port,
      identity: identity,
    );
  }

  Future<void> _savePrefs() async {
    try {
      await _storage.write(key: _themeKey, value: _themeId.storageKey);
      await _storage.write(
        key: _fontSizeKey,
        value: _fontSize.toStringAsFixed(1),
      );
    } catch (_) {}
  }

  void _setTheme(RetroThemeId next) {
    if (next == _themeId) return;
    setState(() {
      _themeId = next;
    });
    unawaited(_savePrefs());
  }

  void _setFontSize(double next) {
    final clamped = next.clamp(10.0, 20.0);
    if (clamped == _fontSize) return;
    setState(() {
      _fontSize = clamped;
    });
    unawaited(_savePrefs());
  }

  Future<void> _openSettings() async {
    final palette = RetroPalette.of(_themeId);
    await showModalBottomSheet<void>(
      context: context,
      backgroundColor: palette.barBg,
      isScrollControlled: true,
      shape: const RoundedRectangleBorder(),
      builder: (sheetContext) {
        return _SettingsSheet(
          initialTheme: _themeId,
          initialFontSize: _fontSize,
          fingerprint: _identity?.fingerprint ?? '생성 중...',
          onThemeChanged: _setTheme,
          onFontSizeChanged: _setFontSize,
          onCopyFingerprint: () async {
            final fp = _identity?.fingerprint;
            if (fp == null) return;
            await Clipboard.setData(ClipboardData(text: fp));
          },
          onRegenerateKey: () async {
            final fresh = await _keyService.regenerateIdentity();
            if (!mounted) return;
            setState(() {
              _identity = fresh;
            });
            if (sheetContext.mounted) {
              Navigator.of(sheetContext).pop();
            }
            if (widget.autoConnect) {
              await _startConnection();
            }
          },
          onResetTrustedHost: () async {
            await _controller.clearTrustedHost(
              BbsServerConfig.host,
              BbsServerConfig.port,
            );
            if (sheetContext.mounted) {
              Navigator.of(sheetContext).pop();
            }
            if (widget.autoConnect) {
              await _startConnection();
            }
          },
        );
      },
    );
  }

  @override
  void dispose() {
    if (_ownsController) {
      _controller.dispose();
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final palette = RetroPalette.of(_themeId);

    return AnimatedBuilder(
      animation: _controller,
      builder: (context, _) {
        final statusText = switch (_controller.status) {
          BbsConnectionStatus.connecting => 'CONNECTING...',
          BbsConnectionStatus.connected => 'CARRIER ON',
          BbsConnectionStatus.disconnected => 'NO CARRIER',
          BbsConnectionStatus.error => 'ERROR',
        };
        final isConnected =
            _controller.status == BbsConnectionStatus.connected;

        return Scaffold(
          backgroundColor: palette.scaffoldBg,
          appBar: AppBar(
            backgroundColor: palette.barBg,
            foregroundColor: palette.textPrimary,
            elevation: 0,
            titleSpacing: 12,
            title: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  'DIALUP-BBS',
                  style: TextStyle(
                    fontFamily: 'monospace',
                    fontSize: 14,
                    fontWeight: FontWeight.bold,
                    color: palette.accent,
                  ),
                ),
                Text(
                  statusText,
                  style: TextStyle(
                    fontFamily: 'monospace',
                    fontSize: 10,
                    color: isConnected ? palette.accent : palette.textMuted,
                  ),
                ),
              ],
            ),
            actions: [
              IconButton(
                tooltip: '글자 작게',
                onPressed: () => _setFontSize(_fontSize - 1),
                icon: const Text(
                  'A-',
                  style: TextStyle(fontFamily: 'monospace', fontSize: 13),
                ),
              ),
              IconButton(
                tooltip: '글자 크게',
                onPressed: () => _setFontSize(_fontSize + 1),
                icon: const Text(
                  'A+',
                  style: TextStyle(fontFamily: 'monospace', fontSize: 13),
                ),
              ),
              IconButton(
                tooltip: '설정',
                onPressed: _openSettings,
                icon: Icon(Icons.settings_outlined, color: palette.accent),
              ),
              IconButton(
                tooltip: isConnected ? '접속 종료' : '재접속',
                onPressed: () {
                  if (isConnected) {
                    _controller.sendLine('x');
                  } else {
                    unawaited(_startConnection());
                  }
                },
                icon: Icon(
                  isConnected ? Icons.call_end : Icons.refresh,
                  color: palette.accent,
                ),
              ),
            ],
          ),
          body: Column(
            children: [
              Expanded(
                child: Padding(
                  padding:
                      const EdgeInsets.symmetric(horizontal: 4, vertical: 2),
                  child: TerminalView(
                    _controller.terminal,
                    theme: palette.terminalTheme,
                    autofocus: true,
                    textStyle: TerminalStyle(
                      fontSize: _fontSize,
                      fontFamily: 'monospace',
                    ),
                  ),
                ),
              ),
              _QuickKeyToolbar(
                palette: palette,
                enabled: isConnected,
                onSendLine: _controller.sendLine,
                onSendRaw: _controller.sendRaw,
              ),
            ],
          ),
        );
      },
    );
  }
}

class _SettingsSheet extends StatefulWidget {
  const _SettingsSheet({
    required this.initialTheme,
    required this.initialFontSize,
    required this.fingerprint,
    required this.onThemeChanged,
    required this.onFontSizeChanged,
    required this.onCopyFingerprint,
    required this.onRegenerateKey,
    required this.onResetTrustedHost,
  });

  final RetroThemeId initialTheme;
  final double initialFontSize;
  final String fingerprint;
  final void Function(RetroThemeId themeId) onThemeChanged;
  final void Function(double fontSize) onFontSizeChanged;
  final Future<void> Function() onCopyFingerprint;
  final Future<void> Function() onRegenerateKey;
  final Future<void> Function() onResetTrustedHost;

  @override
  State<_SettingsSheet> createState() => _SettingsSheetState();
}

class _SettingsSheetState extends State<_SettingsSheet> {
  late RetroThemeId _themeId;
  late double _fontSize;
  String? _notice;

  @override
  void initState() {
    super.initState();
    _themeId = widget.initialTheme;
    _fontSize = widget.initialFontSize;
  }

  @override
  Widget build(BuildContext context) {
    final palette = RetroPalette.of(_themeId);

    return SafeArea(
      top: false,
      child: Container(
        decoration: BoxDecoration(
          color: palette.barBg,
          border: Border(top: BorderSide(color: palette.border)),
        ),
        padding: const EdgeInsets.fromLTRB(18, 16, 18, 20),
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Text(
                '터미널 설정',
                style: TextStyle(
                  fontFamily: 'monospace',
                  fontSize: 15,
                  fontWeight: FontWeight.bold,
                  color: palette.accent,
                ),
              ),
              const SizedBox(height: 14),
              Text(
                'CRT 화면 테마',
                style: TextStyle(
                  fontFamily: 'monospace',
                  fontSize: 12,
                  color: palette.textMuted,
                ),
              ),
              const SizedBox(height: 8),
              Wrap(
                spacing: 8,
                runSpacing: 8,
                children: RetroThemeId.values.map((id) {
                  final selected = id == _themeId;
                  return ChoiceChip(
                    label: Text(
                      id.label,
                      style: TextStyle(
                        fontFamily: 'monospace',
                        color: selected
                            ? palette.scaffoldBg
                            : palette.textPrimary,
                        fontWeight:
                            selected ? FontWeight.bold : FontWeight.normal,
                      ),
                    ),
                    selected: selected,
                    selectedColor: palette.accent,
                    backgroundColor: palette.scaffoldBg,
                    side: BorderSide(color: palette.border),
                    onSelected: (_) {
                      setState(() => _themeId = id);
                      widget.onThemeChanged(id);
                    },
                  );
                }).toList(),
              ),
              const SizedBox(height: 14),
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Text(
                    '글자 크기',
                    style: TextStyle(
                      fontFamily: 'monospace',
                      fontSize: 12,
                      color: palette.textMuted,
                    ),
                  ),
                  Text(
                    '${_fontSize.toStringAsFixed(0)} pt',
                    style: TextStyle(
                      fontFamily: 'monospace',
                      fontSize: 12,
                      color: palette.accent,
                      fontWeight: FontWeight.bold,
                    ),
                  ),
                ],
              ),
              Slider(
                value: _fontSize,
                min: 11,
                max: 18,
                divisions: 7,
                activeColor: palette.accent,
                inactiveColor: palette.border,
                onChanged: (value) {
                  setState(() => _fontSize = value);
                  widget.onFontSizeChanged(value);
                },
              ),
              const SizedBox(height: 10),
              Container(
                padding: const EdgeInsets.all(12),
                decoration: BoxDecoration(
                  color: palette.scaffoldBg,
                  border: Border.all(color: palette.border),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      mainAxisAlignment: MainAxisAlignment.spaceBetween,
                      children: [
                        Text(
                          '내 기기 SSH 키 (자동 로그인)',
                          style: TextStyle(
                            fontFamily: 'monospace',
                            fontSize: 12,
                            color: palette.accent,
                            fontWeight: FontWeight.bold,
                          ),
                        ),
                        TextButton(
                          onPressed: () async {
                            await widget.onCopyFingerprint();
                            if (!mounted) return;
                            setState(() {
                              _notice = '기기 지문을 클립보드에 복사했습니다.';
                            });
                          },
                          child: Text(
                            '복사',
                            style: TextStyle(
                              fontFamily: 'monospace',
                              color: palette.accent,
                            ),
                          ),
                        ),
                      ],
                    ),
                    SelectableText(
                      widget.fingerprint,
                      style: TextStyle(
                        fontFamily: 'monospace',
                        fontSize: 11,
                        color: palette.textPrimary,
                      ),
                    ),
                    const SizedBox(height: 8),
                    Wrap(
                      spacing: 8,
                      runSpacing: 6,
                      children: [
                        OutlinedButton(
                          onPressed: () => unawaited(widget.onRegenerateKey()),
                          style: OutlinedButton.styleFrom(
                            side: BorderSide(color: palette.border),
                          ),
                          child: Text(
                            '새 키 생성',
                            style: TextStyle(
                              fontFamily: 'monospace',
                              fontSize: 12,
                              color: palette.textPrimary,
                            ),
                          ),
                        ),
                        OutlinedButton(
                          onPressed: () =>
                              unawaited(widget.onResetTrustedHost()),
                          style: OutlinedButton.styleFrom(
                            side: BorderSide(color: palette.border),
                          ),
                          child: Text(
                            '호스트 키 초기화',
                            style: TextStyle(
                              fontFamily: 'monospace',
                              fontSize: 12,
                              color: palette.textMuted,
                            ),
                          ),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
              if (_notice != null) ...[
                const SizedBox(height: 8),
                Text(
                  _notice!,
                  style: TextStyle(
                    fontFamily: 'monospace',
                    fontSize: 12,
                    color: palette.accent,
                  ),
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }
}

class _QuickKeyToolbar extends StatelessWidget {
  const _QuickKeyToolbar({
    required this.palette,
    required this.enabled,
    required this.onSendLine,
    required this.onSendRaw,
  });

  final RetroPalette palette;
  final bool enabled;
  final void Function(String command) onSendLine;
  final void Function(String raw) onSendRaw;

  @override
  Widget build(BuildContext context) {
    final keys = <_QuickKeyAction>[
      _QuickKeyAction('↵', () => onSendRaw('\r')),
      _QuickKeyAction('t 광장', () => onSendLine('t')),
      _QuickKeyAction('b 뒤로', () => onSendLine('b')),
      _QuickKeyAction('#', () => onSendRaw('#')),
      _QuickKeyAction('go ', () => onSendRaw('go ')),
      _QuickKeyAction('1', () => onSendLine('1')),
      _QuickKeyAction('2', () => onSendLine('2')),
      _QuickKeyAction('3', () => onSendLine('3')),
      _QuickKeyAction('4', () => onSendLine('4')),
      _QuickKeyAction('5', () => onSendLine('5')),
      _QuickKeyAction('6', () => onSendLine('6')),
      _QuickKeyAction('w 쓰기', () => onSendLine('w')),
      _QuickKeyAction('chat', () => onSendLine('chat')),
      _QuickKeyAction('n 다음', () => onSendLine('n')),
      _QuickKeyAction('p 이전', () => onSendLine('p')),
      _QuickKeyAction('h 도움', () => onSendLine('h')),
      _QuickKeyAction('^C', () => onSendRaw('\x03')),
      _QuickKeyAction('x 종료', () => onSendLine('x')),
    ];

    return Container(
      decoration: BoxDecoration(
        color: palette.barBg,
        border: Border(top: BorderSide(color: palette.border)),
      ),
      child: SafeArea(
        top: false,
        child: SizedBox(
          height: 44,
          child: ListView.separated(
            scrollDirection: Axis.horizontal,
            padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
            itemCount: keys.length,
            separatorBuilder: (_, __) => const SizedBox(width: 6),
            itemBuilder: (context, index) {
              final item = keys[index];
              return OutlinedButton(
                onPressed: enabled ? item.onTap : null,
                style: OutlinedButton.styleFrom(
                  padding: const EdgeInsets.symmetric(horizontal: 10),
                  minimumSize: const Size(38, 32),
                  side: BorderSide(
                    color: enabled ? palette.border : palette.barBg,
                  ),
                  backgroundColor: palette.scaffoldBg,
                  shape: const RoundedRectangleBorder(),
                ),
                child: Text(
                  item.label,
                  style: TextStyle(
                    fontFamily: 'monospace',
                    fontSize: 12,
                    color: enabled ? palette.accent : palette.textMuted,
                  ),
                ),
              );
            },
          ),
        ),
      ),
    );
  }
}

class _QuickKeyAction {
  const _QuickKeyAction(this.label, this.onTap);

  final String label;
  final VoidCallback onTap;
}
