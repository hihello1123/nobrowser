import 'package:flutter/material.dart';

import 'screens/terminal_screen.dart';

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  runApp(const DialupBbsApp());
}

class DialupBbsApp extends StatelessWidget {
  const DialupBbsApp({super.key});

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'DIALUP-BBS',
      debugShowCheckedModeBanner: false,
      theme: ThemeData.dark(useMaterial3: true),
      home: const TerminalScreen(),
    );
  }
}
