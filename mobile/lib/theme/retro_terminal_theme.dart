import 'package:flutter/material.dart';
import 'package:xterm/xterm.dart';

enum RetroThemeId {
  green('그린 CRT', 'green'),
  amber('앰버 CRT', 'amber'),
  blue('하이텔 블루', 'blue');

  const RetroThemeId(this.label, this.storageKey);

  final String label;
  final String storageKey;

  static RetroThemeId fromStorageKey(String? raw) {
    for (final item in values) {
      if (item.storageKey == raw) return item;
    }
    return RetroThemeId.green;
  }

  RetroThemeId next() {
    final idx = (index + 1) % values.length;
    return values[idx];
  }
}

class RetroPalette {
  const RetroPalette({
    required this.id,
    required this.scaffoldBg,
    required this.barBg,
    required this.accent,
    required this.textPrimary,
    required this.textMuted,
    required this.border,
    required this.terminalTheme,
  });

  final RetroThemeId id;
  final Color scaffoldBg;
  final Color barBg;
  final Color accent;
  final Color textPrimary;
  final Color textMuted;
  final Color border;
  final TerminalTheme terminalTheme;

  static RetroPalette of(RetroThemeId id) {
    switch (id) {
      case RetroThemeId.green:
        return _greenPalette;
      case RetroThemeId.amber:
        return _amberPalette;
      case RetroThemeId.blue:
        return _bluePalette;
    }
  }
}

const _greenPalette = RetroPalette(
  id: RetroThemeId.green,
  scaffoldBg: Color(0xFF060B06),
  barBg: Color(0xFF0C160C),
  accent: Color(0xFF39FF14),
  textPrimary: Color(0xFFB8FFB0),
  textMuted: Color(0xFF5D9458),
  border: Color(0xFF1F421E),
  terminalTheme: TerminalTheme(
    cursor: Color(0xFF39FF14),
    selection: Color(0x4439FF14),
    foreground: Color(0xFFB8FFB0),
    background: Color(0xFF060B06),
    black: Color(0xFF060B06),
    red: Color(0xFFFF5F56),
    green: Color(0xFF39FF14),
    yellow: Color(0xFFE5C07B),
    blue: Color(0xFF56B6C2),
    magenta: Color(0xFFC678DD),
    cyan: Color(0xFF56D8C2),
    white: Color(0xFFB8FFB0),
    brightBlack: Color(0xFF4D6B4A),
    brightRed: Color(0xFFFF7B72),
    brightGreen: Color(0xFF6DFF52),
    brightYellow: Color(0xFFFFE082),
    brightBlue: Color(0xFF79E4F2),
    brightMagenta: Color(0xFFE09FF0),
    brightCyan: Color(0xFF7FFFD4),
    brightWhite: Color(0xFFE8FFE5),
    searchHitBackground: Color(0xFF335C2E),
    searchHitBackgroundCurrent: Color(0xFF39FF14),
    searchHitForeground: Color(0xFF060B06),
  ),
);

const _amberPalette = RetroPalette(
  id: RetroThemeId.amber,
  scaffoldBg: Color(0xFF0D0904),
  barBg: Color(0xFF1A1207),
  accent: Color(0xFFFFB000),
  textPrimary: Color(0xFFFFD57E),
  textMuted: Color(0xFF9C7232),
  border: Color(0xFF4A3311),
  terminalTheme: TerminalTheme(
    cursor: Color(0xFFFFB000),
    selection: Color(0x44FFB000),
    foreground: Color(0xFFFFD57E),
    background: Color(0xFF0D0904),
    black: Color(0xFF0D0904),
    red: Color(0xFFFF5F56),
    green: Color(0xFFB8D962),
    yellow: Color(0xFFFFB000),
    blue: Color(0xFF66B2FF),
    magenta: Color(0xFFD688FF),
    cyan: Color(0xFF70D6CE),
    white: Color(0xFFFFD57E),
    brightBlack: Color(0xFF6B5335),
    brightRed: Color(0xFFFF7B72),
    brightGreen: Color(0xFFD2F07D),
    brightYellow: Color(0xFFFFD05B),
    brightBlue: Color(0xFF8CC8FF),
    brightMagenta: Color(0xFFE8AAFF),
    brightCyan: Color(0xFF92EFE6),
    brightWhite: Color(0xFFFFF1D0),
    searchHitBackground: Color(0xFF573B0C),
    searchHitBackgroundCurrent: Color(0xFFFFB000),
    searchHitForeground: Color(0xFF0D0904),
  ),
);

const _bluePalette = RetroPalette(
  id: RetroThemeId.blue,
  scaffoldBg: Color(0xFF061529),
  barBg: Color(0xFF0B2140),
  accent: Color(0xFF4DD0E1),
  textPrimary: Color(0xFFE3F2FD),
  textMuted: Color(0xFF7CA4C7),
  border: Color(0xFF1D4373),
  terminalTheme: TerminalTheme(
    cursor: Color(0xFF4DD0E1),
    selection: Color(0x444DD0E1),
    foreground: Color(0xFFE3F2FD),
    background: Color(0xFF061529),
    black: Color(0xFF040E1C),
    red: Color(0xFFFF6B6B),
    green: Color(0xFF69F0AE),
    yellow: Color(0xFFFFE066),
    blue: Color(0xFF64B5F6),
    magenta: Color(0xFFCE93D8),
    cyan: Color(0xFF4DD0E1),
    white: Color(0xFFE3F2FD),
    brightBlack: Color(0xFF496A8F),
    brightRed: Color(0xFFFF8A80),
    brightGreen: Color(0xFF98F5C3),
    brightYellow: Color(0xFFFFEA8A),
    brightBlue: Color(0xFF90CAF9),
    brightMagenta: Color(0xFFE1BEE7),
    brightCyan: Color(0xFF80DEEA),
    brightWhite: Color(0xFFFFFFFF),
    searchHitBackground: Color(0xFF1E4C7A),
    searchHitBackgroundCurrent: Color(0xFF4DD0E1),
    searchHitForeground: Color(0xFF061529),
  ),
);
