import 'package:cryptography/cryptography.dart';
import 'package:dartssh2/dartssh2.dart';
import 'package:dialup_bbs_mobile/screens/terminal_screen.dart';
import 'package:dialup_bbs_mobile/services/ssh_key_service.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  testWidgets(
    'launches straight into DIALUP-BBS terminal without any address input UI',
    (tester) async {
      final ed25519 = Ed25519();
      final keyPair = await ed25519.newKeyPair();
      final pubKey = await keyPair.extractPublicKey();
      final seed = await keyPair.extractPrivateKeyBytes();
      final pem = encodeOpenSshEd25519Pem(
        seed32: seed,
        publicKey32: pubKey.bytes,
        checkIntOverride: 0x01020304,
      );
      final identity = MobileSshIdentity(
        pem: pem,
        fingerprint: await computeOpenSshSha256Fingerprint(pubKey.bytes),
        keyPairs: SSHKeyPair.fromPem(pem),
      );

      await tester.pumpWidget(
        MaterialApp(
          home: TerminalScreen(
            autoConnect: false,
            initialIdentity: identity,
          ),
        ),
      );
      await tester.pump();

      expect(find.text('DIALUP-BBS'), findsOneWidget);
      expect(find.text('t 광장'), findsOneWidget);
      expect(find.text('b 뒤로'), findsOneWidget);
      expect(find.byType(TextField), findsNothing);

      await tester.tap(find.byIcon(Icons.settings_outlined));
      await tester.pumpAndSettle();

      expect(find.text('터미널 설정'), findsOneWidget);
      expect(find.text('내 기기 SSH 키 (자동 로그인)'), findsOneWidget);
      expect(find.text('호스트 키 초기화'), findsOneWidget);
      expect(find.byType(TextField), findsNothing);
    },
  );
}
