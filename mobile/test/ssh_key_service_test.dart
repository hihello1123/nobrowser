import 'package:cryptography/cryptography.dart';
import 'package:dartssh2/dartssh2.dart';
import 'package:dialup_bbs_mobile/services/ssh_key_service.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('encodeOpenSshEd25519Pem roundtrips with dartssh2', () async {
    final algorithm = Ed25519();
    final keyPair = await algorithm.newKeyPair();
    final publicKey = await keyPair.extractPublicKey();
    final seed = await keyPair.extractPrivateKeyBytes();

    final pem = encodeOpenSshEd25519Pem(
      seed32: seed,
      publicKey32: publicKey.bytes,
      checkIntOverride: 0x12345678,
    );

    expect(pem, startsWith('-----BEGIN OPENSSH PRIVATE KEY-----'));
    expect(pem.trim(), endsWith('-----END OPENSSH PRIVATE KEY-----'));

    final parsed = SSHKeyPair.fromPem(pem);
    expect(parsed, hasLength(1));
    expect(parsed.first, isA<OpenSSHEd25519KeyPair>());

    final fp = await computeOpenSshSha256Fingerprint(publicKey.bytes);
    expect(fp, startsWith('SHA256:'));
    expect(fp.contains('='), isFalse);
  });
}
