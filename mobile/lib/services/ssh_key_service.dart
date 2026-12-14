import 'dart:convert';
import 'dart:math';
import 'dart:typed_data';

import 'package:cryptography/cryptography.dart';
import 'package:dartssh2/dartssh2.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

class MobileSshIdentity {
  const MobileSshIdentity({
    required this.pem,
    required this.fingerprint,
    required this.keyPairs,
  });

  final String pem;
  final String fingerprint;
  final List<SSHKeyPair> keyPairs;
}

class SshKeyService {
  SshKeyService({FlutterSecureStorage? storage})
      : _storage = storage ?? const FlutterSecureStorage();

  static const _pemStorageKey = 'dialup_bbs_ed25519_pem';
  static const _fpStorageKey = 'dialup_bbs_ed25519_fp';

  final FlutterSecureStorage _storage;

  Future<MobileSshIdentity> loadOrCreateIdentity() async {
    final existingPem = await _storage.read(key: _pemStorageKey);
    final existingFp = await _storage.read(key: _fpStorageKey);
    if (existingPem != null &&
        existingPem.trim().isNotEmpty &&
        existingFp != null &&
        existingFp.trim().isNotEmpty) {
      try {
        final pairs = SSHKeyPair.fromPem(existingPem);
        if (pairs.isNotEmpty) {
          return MobileSshIdentity(
            pem: existingPem,
            fingerprint: existingFp,
            keyPairs: pairs,
          );
        }
      } catch (_) {
        // Stored PEM is corrupted; regenerate a fresh keypair below.
      }
    }
    return regenerateIdentity();
  }

  Future<MobileSshIdentity> regenerateIdentity() async {
    final ed25519 = Ed25519();
    final keyPair = await ed25519.newKeyPair();
    final pubKey = await keyPair.extractPublicKey();
    final seed = await keyPair.extractPrivateKeyBytes();

    final pem = encodeOpenSshEd25519Pem(
      seed32: seed,
      publicKey32: pubKey.bytes,
    );
    final fp = await computeOpenSshSha256Fingerprint(pubKey.bytes);
    final pairs = SSHKeyPair.fromPem(pem);

    await _storage.write(key: _pemStorageKey, value: pem);
    await _storage.write(key: _fpStorageKey, value: fp);

    return MobileSshIdentity(
      pem: pem,
      fingerprint: fp,
      keyPairs: pairs,
    );
  }
}

/// Encodes an unencrypted Ed25519 keypair in OpenSSH `openssh-key-v1` PEM format.
String encodeOpenSshEd25519Pem({
  required List<int> seed32,
  required List<int> publicKey32,
  String comment = 'dialup-bbs-mobile',
  int? checkIntOverride,
}) {
  if (seed32.length != 32) {
    throw ArgumentError.value(seed32.length, 'seed32', 'Must be 32 bytes');
  }
  if (publicKey32.length != 32) {
    throw ArgumentError.value(
        publicKey32.length, 'publicKey32', 'Must be 32 bytes');
  }

  final pubBlob = buildOpenSshEd25519PublicBlob(publicKey32);
  final checkInt = checkIntOverride ?? Random.secure().nextInt(0x7fffffff);

  final privBuilder = BytesBuilder();
  _writeUint32(privBuilder, checkInt);
  _writeUint32(privBuilder, checkInt);
  _writeSshString(privBuilder, utf8.encode('ssh-ed25519'));
  _writeSshString(privBuilder, publicKey32);
  _writeSshString(privBuilder, [...seed32, ...publicKey32]);
  _writeSshString(privBuilder, utf8.encode(comment));

  // OpenSSH requires deterministic 1, 2, 3, ... padding up to cipher block size (8).
  var pad = 1;
  while (privBuilder.length % 8 != 0) {
    privBuilder.addByte(pad++);
  }

  final outer = BytesBuilder();
  outer.add(utf8.encode('openssh-key-v1'));
  outer.addByte(0);
  _writeSshString(outer, utf8.encode('none')); // ciphername
  _writeSshString(outer, utf8.encode('none')); // kdfname
  _writeSshString(outer, const []); // kdfoptions
  _writeUint32(outer, 1); // number of keys
  _writeSshString(outer, pubBlob);
  _writeSshString(outer, privBuilder.takeBytes());

  final b64 = base64Encode(outer.takeBytes());
  final lines = <String>['-----BEGIN OPENSSH PRIVATE KEY-----'];
  for (var i = 0; i < b64.length; i += 70) {
    final end = (i + 70 < b64.length) ? i + 70 : b64.length;
    lines.add(b64.substring(i, end));
  }
  lines.add('-----END OPENSSH PRIVATE KEY-----');
  return '${lines.join('\n')}\n';
}

Uint8List buildOpenSshEd25519PublicBlob(List<int> publicKey32) {
  final builder = BytesBuilder();
  _writeSshString(builder, utf8.encode('ssh-ed25519'));
  _writeSshString(builder, publicKey32);
  return builder.takeBytes();
}

/// Computes OpenSSH `SHA256:...` fingerprint matching Go `ssh.FingerprintSHA256`.
Future<String> computeOpenSshSha256Fingerprint(List<int> publicKey32) async {
  final blob = buildOpenSshEd25519PublicBlob(publicKey32);
  final digest = await Sha256().hash(blob);
  final encoded = base64Encode(digest.bytes).replaceAll('=', '');
  return 'SHA256:$encoded';
}

void _writeUint32(BytesBuilder out, int value) {
  final data = ByteData(4)..setUint32(0, value, Endian.big);
  out.add(data.buffer.asUint8List());
}

void _writeSshString(BytesBuilder out, List<int> bytes) {
  _writeUint32(out, bytes.length);
  out.add(bytes);
}
